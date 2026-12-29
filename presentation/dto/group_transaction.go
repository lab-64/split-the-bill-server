package dto

import (
	"github.com/google/uuid"
	"time"
)

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Input/Output DTOs
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

type GroupTransactionOutput struct {
	ID           uuid.UUID           `json:"id"`
	Date         time.Time           `json:"date"`
	GroupID      uuid.UUID           `json:"groupId"`
	GroupName    string              `json:"groupName"`
	Currency     string              `json:"currency"` // currency of the group
	Transactions []TransactionOutput `json:"transactions"`
}

type GroupTransactionInput struct {
	// payments shown to the user before settling; if set, the group is only settled with exactly these payments.
	// Older clients do not send it.
	ExpectedTransactions *[]TransactionInput `json:"expectedTransactions,omitempty"`
}

type TransactionInput struct {
	DebtorID   uuid.UUID `json:"debtorID"`
	CreditorID uuid.UUID `json:"creditorID"`
	Amount     float64   `json:"amount"`
}

type TransactionOutput struct {
	Debtor   UserCoreOutput `json:"debtor"`
	Creditor UserCoreOutput `json:"creditor"`
	Amount   float64        `json:"amount"`
}
