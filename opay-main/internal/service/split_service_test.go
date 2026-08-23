package service

import (
	"context"
	"testing"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5"
)

type fakeSplitRuleFinder struct {
	rule *model.SplitRule
	err  error
}

func (f *fakeSplitRuleFinder) FindActiveRule(ctx context.Context, serviceType, ownerID string) (*model.SplitRule, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.rule == nil {
		return nil, pgx.ErrNoRows
	}
	return f.rule, nil
}

func TestSplitService_Apply_NoRuleFallsBackToZeroCommission(t *testing.T) {
	svc := &SplitService{rules: &fakeSplitRuleFinder{}}

	result, err := svc.Apply(context.Background(), "trip_earning", "driver-1", 100000)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result.SplitRuleID != "" {
		t.Errorf("SplitRuleID = %q, want empty (no rule matched)", result.SplitRuleID)
	}
	if result.PlatformCommissionBP != 0 {
		t.Errorf("PlatformCommissionBP = %d, want 0", result.PlatformCommissionBP)
	}
	if result.PlatformCutCents != 0 {
		t.Errorf("PlatformCutCents = %d, want 0", result.PlatformCutCents)
	}
	if result.NetToEarnerCents != 100000 {
		t.Errorf("NetToEarnerCents = %d, want 100000 (100%% to earner by default)", result.NetToEarnerCents)
	}
}

func TestSplitService_Apply_WithRule(t *testing.T) {
	// 1500 bp = 15% platform commission.
	svc := &SplitService{rules: &fakeSplitRuleFinder{rule: &model.SplitRule{SplitRuleID: "rule-1", PlatformCommissionBP: 1500}}}

	result, err := svc.Apply(context.Background(), "order_earning", "restaurant-1", 100000)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result.SplitRuleID != "rule-1" {
		t.Errorf("SplitRuleID = %q, want rule-1", result.SplitRuleID)
	}
	if result.PlatformCutCents != 15000 {
		t.Errorf("PlatformCutCents = %d, want 15000", result.PlatformCutCents)
	}
	if result.NetToEarnerCents != 85000 {
		t.Errorf("NetToEarnerCents = %d, want 85000", result.NetToEarnerCents)
	}
	if result.PlatformCutCents+result.NetToEarnerCents != 100000 {
		t.Errorf("split doesn't sum to gross: %d + %d != 100000", result.PlatformCutCents, result.NetToEarnerCents)
	}
}
