package model

import (
	"github.com/google/uuid"
	"time"
)

const PasswordResetCodeValidityPeriod = 15 * time.Minute
const PasswordResetMaxAttempts = 5
const PasswordResetResendDelay = time.Minute

type PasswordResetCode struct {
	UserID    uuid.UUID
	CodeHash  []byte
	CreatedAt time.Time
	ExpiresAt time.Time
	Attempts  int
}

func CreatePasswordResetCode(userID uuid.UUID, codeHash []byte) PasswordResetCode {
	now := time.Now()
	return PasswordResetCode{
		UserID:    userID,
		CodeHash:  codeHash,
		CreatedAt: now,
		ExpiresAt: now.Add(PasswordResetCodeValidityPeriod),
	}
}

func (p *PasswordResetCode) IsExpired() bool {
	return time.Now().After(p.ExpiresAt)
}
