package service

import (
	"context"
	"errors"
	"testing"

	"github.com/JpEbuka/opay/internal/model"
)

type fakeSplitRuleManager struct {
	createErr     error
	created       []*model.SplitRule
	listResult    []*model.SplitRule
	deactivateErr error
	deactivated   []string
}

func (f *fakeSplitRuleManager) Create(ctx context.Context, rule *model.SplitRule) (*model.SplitRule, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	rule.SplitRuleID = "rule-1"
	f.created = append(f.created, rule)
	return rule, nil
}

func (f *fakeSplitRuleManager) List(ctx context.Context, serviceType string, limit, offset int) ([]*model.SplitRule, error) {
	return f.listResult, nil
}

func (f *fakeSplitRuleManager) Deactivate(ctx context.Context, splitRuleID string) error {
	f.deactivated = append(f.deactivated, splitRuleID)
	return f.deactivateErr
}

func TestAdminService_CreateSplitRule_Success(t *testing.T) {
	rules := &fakeSplitRuleManager{}
	svc := &AdminService{splitRules: rules}

	rule, err := svc.CreateSplitRule(context.Background(), "order_earning", "restaurant-1", "admin-1", 1500)
	if err != nil {
		t.Fatalf("CreateSplitRule: %v", err)
	}
	if len(rules.created) != 1 {
		t.Fatalf("rules created = %d, want 1", len(rules.created))
	}
	if !rules.created[0].Active {
		t.Error("a newly created split rule must default to active")
	}
	if rule.SplitRuleID != "rule-1" {
		t.Errorf("returned rule ID = %q, want rule-1", rule.SplitRuleID)
	}
}

func TestAdminService_CreateSplitRule_RejectsOutOfRangeCommission(t *testing.T) {
	rules := &fakeSplitRuleManager{}
	svc := &AdminService{splitRules: rules}

	for _, bp := range []int{-1, 10001} {
		_, err := svc.CreateSplitRule(context.Background(), "order_earning", "", "admin-1", bp)
		if !errors.Is(err, ErrInvalidCommission) {
			t.Errorf("CreateSplitRule(bp=%d) error = %v, want ErrInvalidCommission", bp, err)
		}
	}
	if len(rules.created) != 0 {
		t.Error("a rule was created despite an out-of-range commission")
	}
}

func TestAdminService_CreateSplitRule_RequiresServiceType(t *testing.T) {
	rules := &fakeSplitRuleManager{}
	svc := &AdminService{splitRules: rules}

	_, err := svc.CreateSplitRule(context.Background(), "", "", "admin-1", 1000)
	if err == nil {
		t.Fatal("CreateSplitRule() error = nil, want an error for an empty service_type")
	}
}

func TestAdminService_DeactivateSplitRule_PropagatesToRepository(t *testing.T) {
	rules := &fakeSplitRuleManager{}
	svc := &AdminService{splitRules: rules}

	if err := svc.DeactivateSplitRule(context.Background(), "rule-1"); err != nil {
		t.Fatalf("DeactivateSplitRule: %v", err)
	}
	if len(rules.deactivated) != 1 || rules.deactivated[0] != "rule-1" {
		t.Errorf("deactivated = %v, want [rule-1]", rules.deactivated)
	}
}
