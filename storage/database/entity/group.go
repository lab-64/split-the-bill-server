package entity

import (
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Group struct {
	Base
	DeletedAt       gorm.DeletedAt  `gorm:"index"`
	Name            string          `gorm:"not null"`
	Currency        string          `gorm:"not null;default:''"` // ISO 4217 code, empty if not chosen
	OwnerUID        uuid.UUID       `gorm:"type:uuid"`
	Owner           User            `gorm:"foreignKey:OwnerUID; constraint:OnUpdate:CASCADE, OnDelete:CASCADE"` // belongs to user
	Members         []*User         `gorm:"many2many:group_members; constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	Bills           []Bill          `gorm:"foreignKey:GroupID; constraint:OnUpdate:CASCADE,OnDelete:CASCADE"` // has many bills
	GroupInvitation GroupInvitation `gorm:"foreignKey:GroupID; constraint:OnUpdate:CASCADE,OnDelete:CASCADE"` // has one invitation
}
