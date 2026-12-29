package entity

import (
	"github.com/google/uuid"
	"time"
)

// PasswordResetCode stores the hash of the latest password reset code of a user (one code per user)
type PasswordResetCode struct {
	UserID    uuid.UUID `gorm:"type:uuid;primary_key"`
	User      User      `gorm:"foreignKey:UserID; constraint:OnUpdate:CASCADE, OnDelete:CASCADE"`
	CodeHash  []byte    `gorm:"type:bytea;not null"`
	CreatedAt time.Time
	ExpiresAt time.Time `gorm:"not null"`
	Attempts  int       `gorm:"not null;default:0"`
}
