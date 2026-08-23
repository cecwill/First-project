package model

import "time"

// CommissionLedgerEntry is one row explaining how a driver/restaurant
// earnings credit was split - see migrations/schema.sql's own doc comment
// on the commission_ledger table for why this snapshots the split rather
// than pointing at split_rules and recomputing later.
type CommissionLedgerEntry struct {
	LedgerID              string
	TransactionID         string
	SplitRuleID           string // empty if no split_rules row matched (default applied)
	GrossAmountCents      int64
	CommissionAmountCents int64
	NetAmountCents        int64
	OwnerType             string
	ServiceType           string
	CreatedAt             time.Time
}
