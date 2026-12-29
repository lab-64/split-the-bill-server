package dto

import (
	"errors"
	"github.com/google/uuid"
	"regexp"
)

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Input/Output DTOs
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

type GroupInput struct {
	OwnerID  uuid.UUID `json:"ownerID"`
	Name     string    `json:"name"`
	Currency string    `json:"currency,omitempty"` // ISO 4217 code, e.g. EUR; empty keeps the current currency
}

type GroupDetailedOutput struct {
	Owner        UserCoreOutput        `json:"owner"`
	ID           uuid.UUID             `json:"id"`
	Name         string                `json:"name"`
	Currency     string                `json:"currency"` // empty if no currency was chosen for the group
	Members      []UserCoreOutput      `json:"members"`
	Bills        []BillDetailedOutput  `json:"bills"`
	Balance      map[uuid.UUID]float64 `json:"balance,omitempty"`      // include balance only if balance is set
	InvitationID uuid.UUID             `json:"invitationID,omitempty"` // include invitationID only if invitationID is set
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Validators
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (g GroupInput) ValidateInput() error {
	if g.OwnerID == uuid.Nil {
		return ErrGroupOwnerIDRequired

	}
	if g.Name == "" {
		return ErrGroupNameRequired
	}
	if g.Currency != "" && !currencyCodeRegex.MatchString(g.Currency) {
		return ErrGroupCurrencyInvalid
	}
	return nil
}

var currencyCodeRegex = regexp.MustCompile(`^[A-Z]{3}$`)

var ErrGroupNameRequired = errors.New("name is required")
var ErrGroupOwnerIDRequired = errors.New("ownerID is required")
var ErrGroupCurrencyInvalid = errors.New("currency must be a three letter ISO 4217 code")
