package db_storages

import (
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"split-the-bill-server/domain/model"
	"split-the-bill-server/storage"
	. "split-the-bill-server/storage/database"
	"split-the-bill-server/storage/database/converter"
	"split-the-bill-server/storage/database/entity"
)

type UserStorage struct {
	DB *gorm.DB
}

func NewUserStorage(DB *Database) storage.IUserStorage {
	return &UserStorage{DB: DB.Context}
}

func (u *UserStorage) Delete(id uuid.UUID) error {
	// the user entry is anonymised instead of deleted: deleting it would cascade to the bills and groups of the user
	// and change the balances of other users
	return u.DB.Transaction(func(tx *gorm.DB) error {
		for _, query := range []string{
			"DELETE FROM group_members WHERE user_id = ?",
			"DELETE FROM unseen_bills WHERE user_id = ?",
			"DELETE FROM auth_cookies WHERE user_id = ?",
			"DELETE FROM credentials WHERE user_id = ?",
			"DELETE FROM password_reset_codes WHERE user_id = ?",
		} {
			if err := tx.Exec(query, id).Error; err != nil {
				return err
			}
		}
		// remove personal data, the email stays unique
		res := tx.Model(&entity.User{}).Where("id = ?", id).Updates(map[string]interface{}{
			"email":            "deleted-" + id.String() + "@deleted.invalid",
			"username":         model.DeletedUsername,
			"profile_img_path": "",
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return storage.NoSuchUserError
		}
		return nil
	})
}

func (u *UserStorage) GetAll() ([]model.User, error) {
	var users []entity.User
	// find all users in the database
	// TODO: GetAllUsers should not return an error, if no users are found
	tx := u.DB.
		Find(&users)
	if tx.Error != nil {
		return nil, tx.Error
	}

	// return users
	return converter.ToUserModels(users), nil
}

func (u *UserStorage) GetByID(id uuid.UUID) (model.User, error) {
	var user entity.User
	tx := u.DB.Limit(1).
		Find(&user, "id = ?", id)
	if tx.Error != nil {
		if errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return model.User{}, storage.NoSuchUserError
		}
		return model.User{}, tx.Error
	}
	if tx.RowsAffected == 0 {
		return model.User{}, storage.NoSuchUserError
	}
	return converter.ToUserModel(user), nil
}

func (u *UserStorage) GetByEmail(email string) (model.User, error) {
	var user entity.User
	// TODO: Verify that this is in fact not injectable
	tx := u.DB.Take(&user, "email = ?", email)
	if tx.Error != nil {
		if errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return model.User{}, storage.NoSuchUserError
		}
		return model.User{}, tx.Error
	}
	if tx.RowsAffected == 0 {
		return model.User{}, storage.NoSuchUserError
	}
	return converter.ToUserModel(user), nil
}

func (u *UserStorage) Create(user model.User, passwordHash []byte) (model.User, error) {
	item := converter.ToUserEntity(user)

	// run as a transaction to ensure consistency. user shouldn't be created if saving credentials failed and vice versa
	err := u.DB.Transaction(func(tx *gorm.DB) error {
		// store user
		res := tx.Create(&item)

		if res.Error != nil {
			if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
				return storage.UserAlreadyExistsError
			}
			return storage.InvalidUserInputError
		}

		// store credentials
		res = tx.Create(&entity.Credentials{UserID: item.ID, Hash: passwordHash})
		if res.Error != nil {
			return storage.InvalidUserInputError
		}

		return nil
	})

	return converter.ToUserModel(item), err
}

func (u *UserStorage) CreateLightUser(user model.User) (model.User, error) {
	item := converter.ToUserEntity(user)

	res := u.DB.Create(&item)
	if res.Error != nil {
		return model.User{}, res.Error
	}
	return converter.ToUserModel(item), res.Error
}

func (u *UserStorage) Update(user model.User) (model.User, error) {
	userEntity := converter.ToUserEntity(user)

	res := u.DB.Model(&entity.User{}).Where("id = ?", user.ID).Updates(&userEntity) // updates only the fields that are not empty
	if res.Error != nil {
		return model.User{}, res.Error
	}
	return converter.ToUserModel(userEntity), nil
}

func (u *UserStorage) GetCredentials(id uuid.UUID) ([]byte, error) {
	var credentials entity.Credentials
	// get credentials from given user
	res := u.DB.Limit(1).First(&credentials, entity.Credentials{UserID: id})
	if res.Error != nil {
		return nil, storage.NoCredentialsError
	}
	return credentials.Hash, nil
}

func (u *UserStorage) SetCredentials(id uuid.UUID, passwordHash []byte) error {
	// create credentials
	credential := entity.Credentials{UserID: id, Hash: passwordHash}
	// store credentials if they don't exist; update them if they do
	//res := u.DB.Create(&entity.Credentials{UserID: id, Hash: passwordHash})
	res := u.DB.Where(entity.Credentials{UserID: id}).Assign(entity.Credentials{Hash: passwordHash}).FirstOrCreate(&credential)
	if res.Error != nil {
		return storage.InvalidUserInputError
	}
	return nil
}

func (u *UserStorage) SetPasswordResetCode(code model.PasswordResetCode) error {
	codeEntity := converter.ToPasswordResetCodeEntity(code)
	// replace an existing code of the user, UpdateAll would keep the old created_at and break the resend delay
	res := u.DB.
		Omit(clause.Associations).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"code_hash", "created_at", "expires_at", "attempts"}),
		}).
		Create(&codeEntity)
	return res.Error
}

func (u *UserStorage) GetPasswordResetCode(userID uuid.UUID) (model.PasswordResetCode, error) {
	var code entity.PasswordResetCode
	res := u.DB.Take(&code, "user_id = ?", userID)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			return model.PasswordResetCode{}, storage.NoSuchPasswordResetCodeError
		}
		return model.PasswordResetCode{}, res.Error
	}
	return converter.ToPasswordResetCodeModel(code), nil
}

func (u *UserStorage) UsePasswordResetAttempt(userID uuid.UUID) error {
	// increment in a single statement, so parallel requests can not exceed the maximum number of attempts
	res := u.DB.Model(&entity.PasswordResetCode{}).
		Where("user_id = ? AND attempts < ?", userID, model.PasswordResetMaxAttempts).
		UpdateColumn("attempts", gorm.Expr("attempts + 1"))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return storage.NoSuchPasswordResetCodeError
	}
	return nil
}

func (u *UserStorage) DeletePasswordResetCode(userID uuid.UUID) error {
	return u.DB.Delete(&entity.PasswordResetCode{}, "user_id = ?", userID).Error
}
