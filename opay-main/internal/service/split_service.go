package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
)

// defaultPlatformCommissionBP is what SplitService applies when no
// split_rules row matches - the business hasn't decided a real commission
// percentage yet (see migrations/schema.sql's own doc comment on
// split_rules), so the safe default is 0 basis points: the earner keeps
// 100%, the platform keeps nothing, until a human configures a real rule.
const defaultPlatformCommissionBP = 0

const basisPointsDenominator = 10000

type splitRuleFinder interface {
	FindActiveRule(ctx context.Context, serviceType, ownerID string) (*model.SplitRule, error)
}

// SplitResult is what a gross amount split into, and which rule (if any)
// produced it - SplitRuleID is empty when defaultPlatformCommissionBP was
// used, which EarningCreditService's commission_ledger row records as-is
// (a NULL split_rule_id, not a fabricated one).
type SplitResult struct {
	SplitRuleID          string
	PlatformCommissionBP int
	PlatformCutCents     int64
	NetToEarnerCents     int64
}

type SplitService struct {
	rules splitRuleFinder
}

func NewSplitService(rules *repository.SplitRuleRepository) *SplitService {
	return &SplitService{rules: rules}
}

// Apply splits grossAmountCents between the platform and ownerID (a
// driver's or restaurant's authentication user_id/restaurant id) for
// serviceType (e.g. "trip_earning", "order_earning"), using whichever
// split_rules row is currently active for that owner or service, falling
// back to defaultPlatformCommissionBP if none exists. Integer basis-point
// math throughout, not float64 - money math must not accumulate rounding
// error the way float division would.
func (s *SplitService) Apply(
	ctx context.Context,
	serviceType, ownerID string,
	grossAmountCents int64,
) (SplitResult, error) {

	rule, err := s.rules.FindActiveRule(ctx, serviceType, ownerID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SplitResult{}, fmt.Errorf("split: find active rule: %w", err)
	}

	bp := defaultPlatformCommissionBP
	var ruleID string
	if rule != nil {
		bp = rule.PlatformCommissionBP
		ruleID = rule.SplitRuleID
	}

	platformCut := grossAmountCents * int64(bp) / basisPointsDenominator
	net := grossAmountCents - platformCut

	return SplitResult{
		SplitRuleID:          ruleID,
		PlatformCommissionBP: bp,
		PlatformCutCents:     platformCut,
		NetToEarnerCents:     net,
	}, nil
}
