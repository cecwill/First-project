package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/provider"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
)

// VirtualAccountService provisions a depositor-facing bank account with
// EVERY registered payment provider (Monnify, Paystack, ...), not just
// one - the depositor picks whichever account they want to fund, and
// either one credits the same wallet. It depends on provider.Provider,
// never a specific provider's client, so adding a third provider later
// only means adding it to the providers slice this is constructed with,
// never touching this file's logic.
type VirtualAccountService struct {
	repo      *repository.VirtualAccountRepository
	providers []provider.Provider
}

func NewVirtualAccountService(
	repo *repository.VirtualAccountRepository,
	providers []provider.Provider,
) *VirtualAccountService {
	return &VirtualAccountService{
		repo:      repo,
		providers: providers,
	}
}

// CreateVirtualAccounts provisions one account per registered provider
// for userID, skipping any provider that already has one - so a retried
// call (see UserService.Register's own doc comment on resuming a
// partially-failed registration) only ever attempts the providers still
// missing an account, not ones that already succeeded. Returns every
// account that exists once this call returns, whether just-created or
// already there from a prior attempt.
func (s *VirtualAccountService) CreateVirtualAccounts(
	ctx context.Context,
	userID string,
	accountReference string,
	accountName string,
	customerEmail string,
	customerName string,
) ([]*model.VirtualAccount, error) {

	accounts := make([]*model.VirtualAccount, 0, len(s.providers))

	for _, prov := range s.providers {
		providerName := strings.ToUpper(prov.Name())

		existing, err := s.repo.GetByUserIDAndProvider(ctx, userID, providerName)
		if err == nil {
			accounts = append(accounts, existing)
			continue
		} else if err != pgx.ErrNoRows {
			return nil, fmt.Errorf("virtual account: check existing %s account: %w", providerName, err)
		}

		created, err := prov.CreateVirtualAccount(ctx, provider.CreateVirtualAccountParams{
			UserID:           userID,
			AccountReference: accountReference,
			AccountName:      accountName,
			CustomerEmail:    customerEmail,
			CustomerName:     customerName,
		})
		if err != nil {
			return nil, fmt.Errorf("virtual account: create %s account: %w", providerName, err)
		}

		saved, err := s.repo.Create(ctx, &model.VirtualAccount{
			UserID:            userID,
			AccountName:       created.AccountName,
			AccountNumber:     created.AccountNumber,
			BankName:          created.BankName,
			BankCode:          created.BankCode,
			Provider:          providerName,
			ProviderAccountID: created.ProviderRef,
		})
		if err != nil {
			return nil, fmt.Errorf("virtual account: save %s account: %w", providerName, err)
		}
		accounts = append(accounts, saved)
	}

	return accounts, nil
}

// ListByUserID returns every virtual account userID has, one per
// provider - used to show the depositor all their funding options.
func (s *VirtualAccountService) ListByUserID(ctx context.Context, userID string) ([]*model.VirtualAccount, error) {
	return s.repo.ListByUserID(ctx, userID)
}

// ProviderCount reports how many payment providers are currently
// registered - UserService uses this to tell "every provider already has
// an account for this email" (a genuine duplicate registration) apart
// from "some providers still need an account created" (a resumable
// partial registration).
func (s *VirtualAccountService) ProviderCount() int {
	return len(s.providers)
}
