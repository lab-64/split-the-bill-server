package util

import (
	_ "embed"
	"github.com/caitlinelfring/nist-password-validator/password"
	"golang.org/x/crypto/bcrypt"
	"split-the-bill-server/domain"
	"strings"
)

// commonPasswordList is embedded into the binary, so it does not depend on the source code being present at runtime
//
//go:embed common-password-list.txt
var commonPasswordList string

func NewPasswordValidator() (*password.Validator, error) {
	// Setup Password Validation
	var validator = password.NewValidator(false, 8, 64)
	// Validate Passwords
	err := validator.AddCommonPasswords(strings.NewReader(commonPasswordList))
	if err != nil {
		return nil, err
	}
	return validator, nil
}

func HashPassword(pwd string) ([]byte, error) {
	// Hash Password
	return bcrypt.GenerateFromPassword([]byte(pwd), 10)
}

func ComparePassword(hash []byte, pwd string) error {
	// Compare password with hash
	res := bcrypt.CompareHashAndPassword(hash, []byte(pwd))
	if res != nil {
		return domain.InvalidCredentials
	}
	return nil
}
