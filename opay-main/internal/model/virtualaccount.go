package model

import "time"

type VirtualAccount struct {
	VirtualAccountID string `json:"virtual_account_id"`
	UserID           string `json:"user_id"`
	AccountName      string `json:"account_name"`
	AccountNumber    string `json:"account_number"`
	BankName         string `json:"bank_name"`
	BankCode         string `json:"bank_code"`
	Provider         string `json:"provider"`
	// ProviderAccountID is internal bookkeeping (that provider's own
	// customer/reservation ID) - never serialized, no caller needs it and
	// it's an implementation detail of whichever provider issued this
	// account (see internal/provider's own doc comment on Name()/
	// ProviderRef never being exposed).
	ProviderAccountID string    `json:"-"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}
