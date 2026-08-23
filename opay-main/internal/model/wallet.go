package model

import "time"

// OwnerType distinguishes what a wallet is for - a person who is both a
// rider and a driver has two wallet rows under the same UserID, one per
// type (see migrations/schema.sql's own doc comment on wallets.owner_type
// for why). For DRIVER/RESTAURANT/PLATFORM wallets, UserID isn't always a
// literal person: a RESTAURANT wallet's UserID is authentication service's
// restaurants.id, and PLATFORM uses a fixed all-zero sentinel - the column
// stays named user_id because it's the same column CUSTOMER wallets use,
// not because it's always a user.
const (
	OwnerTypeCustomer   = "CUSTOMER"
	OwnerTypeDriver     = "DRIVER"
	OwnerTypeRestaurant = "RESTAURANT"
	OwnerTypePlatform   = "PLATFORM"
)

// PlatformSentinelUserID is the fixed all-zero user_id the one PLATFORM
// wallet is keyed on (seeded by migrations/schema.sql) - not a real
// person, just the row EarningCreditService credits the platform's
// retained commission into.
const PlatformSentinelUserID = "00000000-0000-0000-0000-000000000000"

type Wallet struct {
	WalletID  string    `json:"wallet_id"`
	UserID    string    `json:"user_id"`
	OwnerType string    `json:"owner_type"`
	Balance   float64   `json:"balance"`
	Currency  string    `json:"currency"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
