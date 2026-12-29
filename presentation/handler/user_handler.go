package handler

import (
	"errors"
	"fmt"
	"github.com/caitlinelfring/nist-password-validator/password"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"io"
	"net/http"
	"split-the-bill-server/domain"
	"split-the-bill-server/domain/service"
	. "split-the-bill-server/presentation"
	"split-the-bill-server/presentation/dto"
	"split-the-bill-server/presentation/middleware"
)

type UserHandler struct {
	userService       service.IUserService
	passwordValidator *password.Validator
}

func NewUserHandler(userService *service.IUserService, v *password.Validator) *UserHandler {
	return &UserHandler{userService: *userService, passwordValidator: v}
}

// GetAll 		func get all users
//
//	@Summary	Get all Users
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Success	200	{object}	dto.GeneralResponse{data=[]dto.UserCoreOutput}
//	@Router		/api/user [get]
func (h UserHandler) GetAll(c *fiber.Ctx) error {
	// get all users
	users, err := h.userService.GetAll()
	if err != nil {
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUsersNotFound, err))
	}

	return Success(c, fiber.StatusOK, SuccessMsgUsersFound, users)
}

// GetByID 		func get the user data from a user id
//
//	@Summary	Get User by ID
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Param		id	path		string	true	"User ID"
//	@Success	200	{object}	dto.GeneralResponse{data=dto.UserCoreOutput}
//	@Router		/api/user/{id} [get]
func (h UserHandler) GetByID(c *fiber.Ctx) error {
	// parse parameter
	id := c.Params("id")
	if id == "" {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgParameterRequired, "id"))
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgParseUUID, id, err))
	}
	// get user
	user, err := h.userService.GetByID(uid)
	if err != nil {
		return Error(c, fiber.StatusNotFound, fmt.Sprintf(ErrMsgUserNotFound, err))
	}

	return Success(c, fiber.StatusOK, SuccessMsgUserFound, user)
}

// Delete 		func delete user
//
//	@Summary	Delete User
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Param		id	path		string	true	"User ID"
//	@Success	200	{object}	dto.GeneralResponse
//	@Router		/api/user/{id} [delete]
func (h UserHandler) Delete(c *fiber.Ctx) error {
	// parse parameter
	id := c.Params("id")
	if id == "" {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgParameterRequired, "id"))
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgParseUUID, id, err))
	}
	// get authenticated requesterID from context
	requesterID := c.Locals(middleware.UserKey).(uuid.UUID)
	// delete user
	err = h.userService.Delete(requesterID, uid)
	if err != nil {
		if errors.Is(err, domain.ErrNotAuthorized) {
			return Error(c, fiber.StatusUnauthorized, fmt.Sprintf(ErrMsgUserDelete, err))
		}
		if errors.Is(err, domain.ErrUnsettledBalance) || errors.Is(err, domain.ErrOwnsGroupsWithMembers) {
			return Error(c, fiber.StatusConflict, fmt.Sprintf(ErrMsgUserDelete, err))
		}
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUserDelete, err))
	}

	return Success(c, fiber.StatusOK, SuccessMsgUserDelete, nil)
}

// Register 	func register user
//
//	@Summary	Register User
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Param		request	body		dto.UserInput	true	"Request Body"
//	@Success	200		{object}	dto.GeneralResponse{data=dto.UserCoreOutput}
//	@Router		/api/user [post]
func (h UserHandler) Register(c *fiber.Ctx) error {
	// parse user from request
	var request dto.UserInput
	if err := c.BodyParser(&request); err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgUserParse, err))
	}
	// validate inputs
	err := request.ValidateInputs()
	if err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgInputsInvalid, err))
	}
	if err = h.passwordValidator.ValidatePassword(request.Password); err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgBadPassword, err))
	}
	// create user
	user, err := h.userService.Create(request)
	if err != nil {
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUserCreate, err))
	}

	return Success(c, fiber.StatusCreated, SuccessMsgUserCreate, user)
}

// RegisterLightUser func register user without account and logs in the user
//
//	@Summary	Register and Login User without Account
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Param		request	body		dto.LightUserInput	true	"Request Body"
//	@Success	200		{object}	dto.GeneralResponse{data=dto.UserCoreOutput}
//	@Router		/api/user/noaccount [post]
func (h UserHandler) RegisterLightUser(c *fiber.Ctx) error {
	// parse user from request
	var request dto.LightUserInput
	if err := c.BodyParser(&request); err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgUserParse, err))
	}
	// validate inputs
	if request.Username == "" {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgInputsInvalid, errors.New("username is required")))
	}
	// create user
	user, sc, err := h.userService.CreateLightUser(request)
	if err != nil {
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUserCreate, err))
	}
	// create response cookie
	// TODO: add Secure flag after development (cookie will only be sent over HTTPS)
	cookie := fiber.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    sc.Token.String(),
		Expires:  sc.ValidBefore,
		HTTPOnly: true,
		//Secure:   true,
	}
	c.Cookie(&cookie)

	return Success(c, fiber.StatusCreated, SuccessMsgUserCreate, user)
}

// Login 		uses the given login credentials for login and returns an authentication token for the user.
//
//	@Summary	Login User
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Param		request	body		dto.UserInput	true	"Request Body"
//	@Success	200		{object}	dto.GeneralResponse{data=dto.UserCoreOutput}
//	@Router		/api/user/login [post]
func (h UserHandler) Login(c *fiber.Ctx) error {
	// parse user from request
	var userCredentials dto.UserInput
	if err := c.BodyParser(&userCredentials); err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgUserCredentialsParse, err))
	}
	// validate inputs
	err := userCredentials.ValidateInputs()
	if err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgInputsInvalid, err))
	}
	// login user
	user, sc, err := h.userService.Login(userCredentials)
	if err != nil {
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUserLogin, err))
	}
	// create response cookie
	// TODO: add Secure flag after development (cookie will only be sent over HTTPS)
	cookie := fiber.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    sc.Token.String(),
		Expires:  sc.ValidBefore,
		HTTPOnly: true,
		//Secure:   true,
	}
	c.Cookie(&cookie)

	return Success(c, fiber.StatusOK, SuccessMsgUserLogin, user)
}

// Logout 		func logout user
//
//	@Summary	Logout User
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Success	200	{object}	dto.GeneralResponse
//	@Router		/api/user/logout [post]
func (h UserHandler) Logout(c *fiber.Ctx) error {
	// get auth token from request
	token := c.Cookies(middleware.SessionCookieName)
	authToken, err := uuid.Parse(token)
	if err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgParseUUID, token, err))
	}
	// get authenticated requesterID from context
	requesterID := c.Locals(middleware.UserKey).(uuid.UUID)
	// logout user
	err = h.userService.Logout(requesterID, authToken)
	if err != nil {
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUserLogout, err))
	}
	// delete cookie
	c.ClearCookie(middleware.SessionCookieName)

	return Success(c, fiber.StatusOK, SuccessMsgUserLogout, nil)
}

// Update 		func update user's username and profile image
//
//	@Summary	Update User
//	@Tags		User
//	@Accept		json
//	@Produce	multipart/form-data
//	@Param		id		path		string			true	"User ID"
//	@Param		request	formData	dto.UserInput	true	"Request Body"
//	@Param		image	formData	file			false	"User Image"
//	@Success	200		{object}	dto.GeneralResponse
//	@Router		/api/user/{id} [put]
func (h UserHandler) Update(c *fiber.Ctx) error {
	// parse parameter
	id := c.Params("id")
	if id == "" {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgParameterRequired, "id"))
	}
	userID, err := uuid.Parse(id)
	if err != nil {
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgParseUUID, id, err))
	}
	// parse user from request
	var user dto.UserInput
	if err = c.BodyParser(&user); err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgUserParse, err))
	}
	// try to parse file
	var data []byte
	file, err := c.FormFile("image")
	// err == nil -> image is included
	if err == nil {
		// read the file content
		content, fileErr := file.Open()
		if fileErr != nil {
			return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUserImageUpload, fileErr))
		}
		defer content.Close()
		// convert file to byte array
		data, fileErr = io.ReadAll(content)
		if fileErr != nil {
			return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUserImageUpload, fileErr))
		}
		// check for image type
		contentType := http.DetectContentType(data)
		if err = user.ValidateImgContentType(contentType); err != nil {
			return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgUserUpdate, err))
		}
	}
	// validate password if set
	if user.Password != "" {
		if err = h.passwordValidator.ValidatePassword(user.Password); err != nil {
			return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgBadPassword, err))
		}
	}
	// get authenticated requesterID from context
	requesterID := c.Locals(middleware.UserKey).(uuid.UUID)
	// update user
	retUser, err := h.userService.Update(requesterID, userID, user, data)
	if err != nil {
		if errors.Is(err, domain.ErrNotAuthorized) {
			return Error(c, fiber.StatusUnauthorized, fmt.Sprintf(ErrMsgUserUpdate, err))
		}
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgUserUpdate, err))
	}

	return Success(c, fiber.StatusOK, SuccessMsgUserUpdate, retUser)
}

// RequestPasswordReset sends a password reset code to the email, if an account with a password exists for it.
//
//	@Summary	Request Password Reset
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Param		request	body		dto.PasswordResetRequestInput	true	"Request Body"
//	@Success	200		{object}	dto.GeneralResponse
//	@Router		/api/user/password-reset/request [post]
func (h UserHandler) RequestPasswordReset(c *fiber.Ctx) error {
	var request dto.PasswordResetRequestInput
	if err := c.BodyParser(&request); err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgUserParse, err))
	}
	if request.Email == "" {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgInputsInvalid, dto.ErrEmailRequired))
	}
	err := h.userService.RequestPasswordReset(request.Email)
	if err != nil {
		if errors.Is(err, domain.ErrMailNotConfigured) {
			return Error(c, fiber.StatusServiceUnavailable, fmt.Sprintf(ErrMsgPasswordReset, err))
		}
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgPasswordReset, err))
	}

	return Success(c, fiber.StatusOK, SuccessMsgPasswordResetRequested, nil)
}

// ConfirmPasswordReset sets a new password, if the reset code is valid.
//
//	@Summary	Confirm Password Reset
//	@Tags		User
//	@Accept		json
//	@Produce	json
//	@Param		request	body		dto.PasswordResetConfirmInput	true	"Request Body"
//	@Success	200		{object}	dto.GeneralResponse
//	@Router		/api/user/password-reset/confirm [post]
func (h UserHandler) ConfirmPasswordReset(c *fiber.Ctx) error {
	var request dto.PasswordResetConfirmInput
	if err := c.BodyParser(&request); err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgUserParse, err))
	}
	if request.Email == "" || request.Code == "" {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgPasswordReset, domain.ErrInvalidResetCode))
	}
	if err := h.passwordValidator.ValidatePassword(request.Password); err != nil {
		return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgBadPassword, err))
	}
	err := h.userService.ConfirmPasswordReset(request.Email, request.Code, request.Password)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidResetCode) {
			return Error(c, fiber.StatusBadRequest, fmt.Sprintf(ErrMsgPasswordReset, err))
		}
		return Error(c, fiber.StatusInternalServerError, fmt.Sprintf(ErrMsgPasswordReset, err))
	}

	return Success(c, fiber.StatusOK, SuccessMsgPasswordReset, nil)
}
