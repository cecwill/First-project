package model

import "time"

type PlatformLedger struct {
	PlatformId    string    `JSON:"platform_ledger_id"`
	References    string    `JSON:"references"`
	TransactionID int64     `JSON:"transaction_id"`
	Amount        int64     `JSON:"amount"`
	Status        string    `JSON:"status"`
	ServiceType   string    `JSON:"service_type"`
	CreatedAt     time.Time `JSON:"created_at"`
	UpdatedAt     time.Time `JSON:"updated_at"`
}
