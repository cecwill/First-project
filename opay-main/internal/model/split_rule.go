package model

import "time"

// SplitRule is one configurable platform-commission rule - see
// migrations/schema.sql's own doc comment on the split_rules table for why
// this exists with zero rows by default and how SplitService falls back
// when nothing matches.
type SplitRule struct {
	SplitRuleID          string
	ServiceType          string
	OwnerID              string
	PlatformCommissionBP int
	EffectiveFrom        time.Time
	EffectiveTo          *time.Time
	Active               bool
	CreatedBy            string
	CreatedAt            time.Time
}
