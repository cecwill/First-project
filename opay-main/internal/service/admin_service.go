package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
)

// ErrInvalidCommission means a caller tried to set
// platform_commission_bp outside [0, 10000] (0%-100%).
var ErrInvalidCommission = errors.New("platform_commission_bp must be between 0 and 10000")

// Narrow interfaces for what AdminService actually needs from each
// collaborator - same reasoning as every other service in this package.
// *repository.WalletRepository/*repository.TransactionRepository/
// *repository.SplitRuleRepository all already satisfy these structurally.

type walletLister interface {
	ListByOwnerType(ctx context.Context, ownerType string, limit, offset int) ([]*model.Wallet, error)
}

type transactionLister interface {
	ListByServiceType(ctx context.Context, serviceType string, limit, offset int) ([]*model.Transaction, error)
}

type splitRuleManager interface {
	Create(ctx context.Context, rule *model.SplitRule) (*model.SplitRule, error)
	List(ctx context.Context, serviceType string, limit, offset int) ([]*model.SplitRule, error)
	Deactivate(ctx context.Context, splitRuleID string) error
}

// AdminService is the read-only listing + split-rule management surface
// admin-service (a forthcoming separate repo - see this platform's
// wallet/dashboard plan, Phase 2) aggregates across every backend service.
// Not permission-gated here - see this file's own callers in
// internal/handler/admin_handler.go for that note.
type AdminService struct {
	wallets      walletLister
	transactions transactionLister
	splitRules   splitRuleManager
}

func NewAdminService(
	wallets *repository.WalletRepository,
	transactions *repository.TransactionRepository,
	splitRules *repository.SplitRuleRepository,
) *AdminService {
	return &AdminService{wallets: wallets, transactions: transactions, splitRules: splitRules}
}

func (s *AdminService) ListWallets(ctx context.Context, ownerType string, limit, offset int) ([]*model.Wallet, error) {
	return s.wallets.ListByOwnerType(ctx, ownerType, limit, offset)
}

func (s *AdminService) ListTransactions(ctx context.Context, serviceType string, limit, offset int) ([]*model.Transaction, error) {
	return s.transactions.ListByServiceType(ctx, serviceType, limit, offset)
}

// CreateSplitRule adds a new split rule - see split_rules' own doc comment
// in migrations/schema.sql for why this is append-only (never mutates an
// existing rule; see DeactivateSplitRule for how a commission actually
// changes).
func (s *AdminService) CreateSplitRule(ctx context.Context, serviceType, ownerID, createdBy string, platformCommissionBP int) (*model.SplitRule, error) {
	if platformCommissionBP < 0 || platformCommissionBP > 10000 {
		return nil, ErrInvalidCommission
	}
	if serviceType == "" {
		return nil, fmt.Errorf("service_type is required")
	}

	return s.splitRules.Create(ctx, &model.SplitRule{
		ServiceType:          serviceType,
		OwnerID:              ownerID,
		PlatformCommissionBP: platformCommissionBP,
		CreatedBy:            createdBy,
		Active:               true,
	})
}

func (s *AdminService) ListSplitRules(ctx context.Context, serviceType string, limit, offset int) ([]*model.SplitRule, error) {
	return s.splitRules.List(ctx, serviceType, limit, offset)
}

// DeactivateSplitRule turns a rule off - SplitService will fall back to
// the next-most-specific active rule (or the zero-commission default) the
// moment this commits. To actually change a commission percentage: create
// the new rule first, then deactivate the old one - not the other order,
// which would leave a brief window with no active rule for that
// service_type/owner_id.
func (s *AdminService) DeactivateSplitRule(ctx context.Context, splitRuleID string) error {
	return s.splitRules.Deactivate(ctx, splitRuleID)
}
