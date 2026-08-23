package model

import (
	"time"
)

type Transaction struct {
	TransactionID     string        `jSON:"transaction_id"`
	WalletID          string        `jSON:"wallet_id"`
	Amount            int64         `jSON:"amount"`
	Type              string        `jSON:"type"`
	Reference         string        `jSON:"reference"`
	BalanceBefore     float64       `jSON:"balance_before"`
	BalanceAfter      float64       `jSON:"balance_after"`
	ProviderAccountID string        `jSON:"provider_account_id"`
	PaymentProvider   string        `jSON:"payment_provider"`
	Status            string        `jSON:"status"`
	ServiceType       string        `jSON:"service_type"`
	ServiceReference  string        `jSON:"service_reference"`
	Metadata          []interface{} `jSON:"metadata"`
	CreatedAt         time.Time     `jSON:"created_at"`
	UpdatedAt         time.Time     `jSON:"updated_at"`
}
