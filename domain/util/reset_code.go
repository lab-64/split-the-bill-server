package util

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// GenerateResetCode returns a cryptographically secure random 6-digit code
func GenerateResetCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
