package impl

import (
	"errors"
	"fmt"
	"github.com/google/uuid"
	"log"
	"split-the-bill-server/domain"
	"split-the-bill-server/domain/converter"
	"split-the-bill-server/domain/model"
	. "split-the-bill-server/domain/service"
	"split-the-bill-server/domain/util"
	"split-the-bill-server/presentation/dto"
	"split-the-bill-server/storage"
	"strings"
	"time"
)

const passwordResetSubject = "SplitIt: Your password reset code"
const passwordResetBody = `Hello %s,

your code to reset your SplitIt password is:

%s

The code is valid for 15 minutes. If you did not request a password reset, you can ignore this email.

Your SplitIt Team`

type UserService struct {
	userStorage   storage.IUserStorage
	cookieStorage storage.ICookieStorage
	groupStorage  storage.IGroupStorage
	mailer        IMailer
}

func NewUserService(userStorage *storage.IUserStorage, cookieStorage *storage.ICookieStorage, groupStorage *storage.IGroupStorage, mailer IMailer) IUserService {
	return &UserService{userStorage: *userStorage, cookieStorage: *cookieStorage, groupStorage: *groupStorage, mailer: mailer}
}

func (u *UserService) Delete(requesterID uuid.UUID, id uuid.UUID) error {
	// Authorization
	if requesterID != id {
		return domain.ErrNotAuthorized
	}

	groups, err := u.groupStorage.GetGroups(id, uuid.Nil)
	if err != nil {
		return err
	}
	var unsettledGroups, ownedGroupsWithMembers []string
	var ownedGroupsWithoutMembers []uuid.UUID
	for _, group := range groups {
		// open debts or credits would change the balances of the other members
		balance := group.CalculateBalance()
		if !model.IsSettled(balance[id]) {
			unsettledGroups = append(unsettledGroups, group.Name)
		}
		if group.Owner.ID == id {
			if len(group.Members) > 1 {
				ownedGroupsWithMembers = append(ownedGroupsWithMembers, group.Name)
			} else {
				ownedGroupsWithoutMembers = append(ownedGroupsWithoutMembers, group.ID)
			}
		}
	}
	if len(unsettledGroups) > 0 {
		return fmt.Errorf("%w in: %s", domain.ErrUnsettledBalance, strings.Join(unsettledGroups, ", "))
	}
	if len(ownedGroupsWithMembers) > 0 {
		return fmt.Errorf("%w: %s", domain.ErrOwnsGroupsWithMembers, strings.Join(ownedGroupsWithMembers, ", "))
	}

	// groups without other members are deleted together with the account
	for _, groupID := range ownedGroupsWithoutMembers {
		if err = u.groupStorage.DeleteGroup(groupID); err != nil {
			return err
		}
	}
	// anonymise the user, bills stay for the balances of the other members
	if err = u.userStorage.Delete(id); err != nil {
		return err
	}
	// the profile image is personal data as well, the account is already anonymised if this fails
	if err = util.DeleteUserFiles(id); err != nil {
		log.Printf("Could not delete files of deleted user %s: %v", id, err)
	}
	return nil
}

func (u *UserService) GetAll() ([]dto.UserCoreOutput, error) {
	users, err := u.userStorage.GetAll()
	if err != nil {
		return []dto.UserCoreOutput{}, err
	}

	usersDTO := make([]dto.UserCoreOutput, len(users))

	for i, user := range users {
		usersDTO[i] = converter.ToUserCoreDTO(&user)
	}

	return usersDTO, err
}

func (u *UserService) GetByID(id uuid.UUID) (dto.UserCoreOutput, error) {
	user, err := u.userStorage.GetByID(id)
	if err != nil {
		return dto.UserCoreOutput{}, err
	}

	return converter.ToUserCoreDTO(&user), err
}

func (u *UserService) Create(userDTO dto.UserInput) (dto.UserCoreOutput, error) {
	// default username, extract from email
	username := strings.Split(userDTO.Email, "@")[0]
	// use username if provided
	if userDTO.Username != "" {
		username = userDTO.Username
	}
	user := model.CreateUser(uuid.New(), userDTO.Email, username, "")
	passwordHash, err := util.HashPassword(userDTO.Password)
	if err != nil {
		return dto.UserCoreOutput{}, err
	}

	user, err = u.userStorage.Create(user, passwordHash)
	if err != nil {
		return dto.UserCoreOutput{}, err
	}

	return converter.ToUserCoreDTO(&user), err
}

func (u *UserService) CreateLightUser(userDTO dto.LightUserInput) (dto.UserCoreOutput, model.AuthCookie, error) {
	// generate temporary unique email
	userID := uuid.New()
	email := userID.String()[:8] + "@split-it.eu"
	user := model.CreateUser(userID, email, userDTO.Username, "")
	user, err := u.userStorage.CreateLightUser(user)
	if err != nil {
		return dto.UserCoreOutput{}, model.AuthCookie{}, err
	}
	// create session cookie
	sc := model.GenerateSessionCookie(user.ID)
	cookie, err := u.cookieStorage.AddAuthenticationCookie(sc)
	if err != nil {
		return dto.UserCoreOutput{}, model.AuthCookie{}, err
	}
	return converter.ToUserCoreDTO(&user), cookie, nil
}

func (u *UserService) Login(userInput dto.UserInput) (dto.UserCoreOutput, model.AuthCookie, error) {
	// Log-in user, get authentication cookie
	user, err := u.userStorage.GetByEmail(userInput.Email)
	if err != nil {
		return dto.UserCoreOutput{}, model.AuthCookie{}, err
	}

	credentials, err := u.userStorage.GetCredentials(user.ID)
	if err != nil {
		return dto.UserCoreOutput{}, model.AuthCookie{}, err
	}

	err = util.ComparePassword(credentials, userInput.Password)
	if err != nil {
		return dto.UserCoreOutput{}, model.AuthCookie{}, err
	}

	sc := model.GenerateSessionCookie(user.ID)

	cookie, err := u.cookieStorage.AddAuthenticationCookie(sc)
	if err != nil {
		return dto.UserCoreOutput{}, model.AuthCookie{}, err
	}

	return converter.ToUserCoreDTO(&user), cookie, err
}

func (u *UserService) Logout(requesterID uuid.UUID, token uuid.UUID) error {
	// get cookie
	cookie, err := u.cookieStorage.GetCookieFromToken(token)
	if err != nil {
		return err
	}
	// Authorization
	if requesterID != cookie.UserID {
		return domain.ErrNotAuthorized
	}
	err = u.cookieStorage.Delete(token)
	return err
}

func (u *UserService) Update(requesterID uuid.UUID, userID uuid.UUID, userDTO dto.UserInput, file []byte) (dto.UserCoreOutput, error) {
	// Authorization
	if requesterID != userID {
		return dto.UserCoreOutput{}, domain.ErrNotAuthorized
	}
	// Get user
	userModel, err := u.userStorage.GetByID(userID)
	if err != nil {
		return dto.UserCoreOutput{}, err
	}
	// store profile image if file is included
	filePath := ""
	if file != nil {
		filePath, err = util.StoreFile(file, userID)
		if err != nil {
			return dto.UserCoreOutput{}, err
		}
	}
	// update user fields if not empty
	userModel.UpdateNotEmpty(userDTO.Email, userDTO.Username, filePath)
	updatedUser, err := u.userStorage.Update(userModel)
	if err != nil {
		return dto.UserCoreOutput{}, err
	}
	// store credentials if password is included
	if userDTO.Password != "" {
		passwordHash, err := util.HashPassword(userDTO.Password)
		if err != nil {
			return dto.UserCoreOutput{}, err
		}
		err = u.userStorage.SetCredentials(userID, passwordHash)
		if err != nil {
			return dto.UserCoreOutput{}, err
		}
	}

	return converter.ToUserCoreDTO(&updatedUser), err
}

func (u *UserService) RequestPasswordReset(email string) error {
	if !u.mailer.IsConfigured() {
		return domain.ErrMailNotConfigured
	}
	// unknown emails are not reported, so the response does not reveal which emails are registered
	user, err := u.userStorage.GetByEmail(email)
	if err != nil {
		if errors.Is(err, storage.NoSuchUserError) {
			return nil
		}
		return err
	}
	// users without account have no password to reset
	if _, err = u.userStorage.GetCredentials(user.ID); err != nil {
		return nil
	}
	// do not send a new code if the last one was just sent
	if code, err := u.userStorage.GetPasswordResetCode(user.ID); err == nil && time.Since(code.CreatedAt) < model.PasswordResetResendDelay {
		return nil
	}

	code, err := util.GenerateResetCode()
	if err != nil {
		return err
	}
	codeHash, err := util.HashPassword(code)
	if err != nil {
		return err
	}
	if err = u.userStorage.SetPasswordResetCode(model.CreatePasswordResetCode(user.ID, codeHash)); err != nil {
		return err
	}
	u.mailer.Send(user.Email, passwordResetSubject, fmt.Sprintf(passwordResetBody, user.Username, code))
	return nil
}

func (u *UserService) ConfirmPasswordReset(email string, code string, password string) error {
	user, err := u.userStorage.GetByEmail(email)
	if err != nil {
		if errors.Is(err, storage.NoSuchUserError) {
			return domain.ErrInvalidResetCode
		}
		return err
	}
	resetCode, err := u.userStorage.GetPasswordResetCode(user.ID)
	if err != nil {
		if errors.Is(err, storage.NoSuchPasswordResetCodeError) {
			return domain.ErrInvalidResetCode
		}
		return err
	}
	if resetCode.IsExpired() {
		if err = u.userStorage.DeletePasswordResetCode(user.ID); err != nil {
			return err
		}
		return domain.ErrInvalidResetCode
	}
	// every attempt counts, the code is invalid after the maximum number of attempts
	if err = u.userStorage.UsePasswordResetAttempt(user.ID); err != nil {
		if errors.Is(err, storage.NoSuchPasswordResetCodeError) {
			return domain.ErrInvalidResetCode
		}
		return err
	}
	if util.ComparePassword(resetCode.CodeHash, code) != nil {
		return domain.ErrInvalidResetCode
	}

	// store new password
	passwordHash, err := util.HashPassword(password)
	if err != nil {
		return err
	}
	if err = u.userStorage.SetCredentials(user.ID, passwordHash); err != nil {
		return err
	}
	if err = u.userStorage.DeletePasswordResetCode(user.ID); err != nil {
		return err
	}
	// log out all sessions, the old password may have been compromised
	for _, cookie := range u.cookieStorage.GetCookiesForUser(user.ID) {
		if err = u.cookieStorage.Delete(cookie.Token); err != nil {
			return err
		}
	}
	return nil
}
