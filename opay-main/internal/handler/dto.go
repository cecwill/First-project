package handler

type CreateWalletRequest struct {
	UserID string `json:"user_id"`
}

// CreateSplitRuleRequest - OwnerID empty means a service-wide default
// rule; non-empty scopes it to one driver/restaurant, overriding the
// default for them specifically (see SplitRuleRepository.FindActiveRule's
// own doc comment for the lookup precedence).
type CreateSplitRuleRequest struct {
	ServiceType          string `json:"service_type"`
	OwnerID              string `json:"owner_id,omitempty"`
	PlatformCommissionBP int    `json:"platform_commission_bp"`
	CreatedBy            string `json:"created_by,omitempty"`
}
