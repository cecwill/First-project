package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/provider"
	"github.com/jackc/pgx/v5"
)

// defaultLookback bounds how far back each sweep re-checks - wide enough
// to catch a webhook delayed by an extended outage, narrow enough that a
// single sweep stays a cheap, bounded call to each provider's search API.
const defaultLookback = 48 * time.Hour

// depositCrediter is the one method ReconciliationService needs from
// WebhookService - narrowed so tests can fake it without a real DB
// connection behind it.
type depositCrediter interface {
	CreditDeposit(ctx context.Context, paymentReference, accountReference, providerName string, amount float64) error
}

// userByEmailFinder resolves provider.PaymentEvent.CustomerEmail back to
// this platform's own user ID - narrowed from *repository.UserRepository
// so tests can fake it. Only needed for a provider whose search response
// can't carry AccountReference itself (see Monnify's adapter/client doc
// comments for why); a provider that already resolves it doesn't touch
// this at all.
type userByEmailFinder interface {
	GetByEmail(ctx context.Context, email string) (*model.User, error)
}

// ReconciliationService periodically re-checks every registered payment
// provider's own transaction history against what this service has
// recorded, to catch a deposit whose webhook never arrived (network
// issue, this service being down at the time, etc.) - the webhook path
// alone has no way to discover a transaction it was never told about.
// Sweeps every provider, not just one: a depositor can fund either their
// Monnify or Paystack account (see VirtualAccountService), so a missed
// webhook could be sitting on either provider's side.
type ReconciliationService struct {
	webhooks  depositCrediter
	providers []provider.Provider
	users     userByEmailFinder
	lookback  time.Duration
}

func NewReconciliationService(webhooks depositCrediter, providers []provider.Provider, users userByEmailFinder) *ReconciliationService {
	return &ReconciliationService{
		webhooks:  webhooks,
		providers: providers,
		users:     users,
		lookback:  defaultLookback,
	}
}

// Run performs one reconciliation sweep across every registered provider:
// lists each one's own PAID transactions in the lookback window (see each
// provider's own SearchPaidTransactions/adapter doc comments for that
// provider's "unverified contract" caveats, where applicable) and credits
// any this service has no local record of yet. Safe to call repeatedly/
// concurrently - every credit goes through WebhookService.CreditDeposit,
// the same idempotent, unique-constraint-guarded path the webhook
// handlers themselves use, so a transaction a webhook already processed
// is a safe no-op here too.
func (s *ReconciliationService) Run(ctx context.Context) error {
	now := time.Now().UTC()
	from := now.Add(-s.lookback)

	var errs []error
	for _, prov := range s.providers {
		if err := s.sweepProvider(ctx, prov, from, now); err != nil {
			// One provider's sweep failing (e.g. that provider's API is
			// down) shouldn't stop the others from being checked.
			errs = append(errs, fmt.Errorf("%s: %w", prov.Name(), err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("reconciliation: %d provider(s) failed: %v", len(errs), errs)
	}
	return nil
}

func (s *ReconciliationService) sweepProvider(ctx context.Context, prov provider.Provider, from, to time.Time) error {
	events, err := prov.SearchPaidTransactions(ctx, from, to)
	if err != nil {
		return fmt.Errorf("search transactions: %w", err)
	}

	for _, event := range events {
		if event.Status != provider.StatusPaid {
			continue
		}

		accountReference, err := s.resolveAccountReference(ctx, event)
		if err != nil {
			// Same "log and move on" reasoning as the CreditDeposit
			// error case below - one unresolvable record shouldn't abort
			// the rest of the sweep.
			log.Printf("reconciliation (%s): resolve account for %s: %v", prov.Name(), event.PaymentReference, err)
			continue
		}

		if err := s.webhooks.CreditDeposit(ctx, event.PaymentReference, accountReference, prov.Name(), event.Amount); err != nil {
			// One bad record shouldn't abort the rest of this provider's
			// sweep - log and move on. The next scheduled sweep retries
			// this reference too (CreditDeposit is idempotent), so a
			// transient failure here self-heals; a persistent one (e.g.
			// the account lookup consistently failing) stays visible in
			// the logs on every sweep instead of silently vanishing.
			log.Printf("reconciliation (%s): credit %s: %v", prov.Name(), event.PaymentReference, err)
		}
	}
	return nil
}

// resolveAccountReference returns the user ID CreditDeposit needs to
// find the right virtual account. Most providers (Paystack, and every
// provider's real-time webhook path) already put it straight into
// event.AccountReference. Monnify's search response can't - see
// SearchedTransaction's own doc comment - so its events carry
// CustomerEmail instead, and this resolves that back to a user ID the
// same way authentication's own signup guarantees it's unique: one
// user, one email, one virtual account per provider.
func (s *ReconciliationService) resolveAccountReference(ctx context.Context, event provider.PaymentEvent) (string, error) {
	if event.AccountReference != "" {
		return event.AccountReference, nil
	}
	if event.CustomerEmail == "" {
		return "", errors.New("payment event has neither an account reference nor a customer email to resolve")
	}

	user, err := s.users.GetByEmail(ctx, event.CustomerEmail)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("no user found for customer email %q", event.CustomerEmail)
		}
		return "", fmt.Errorf("look up user by email: %w", err)
	}
	return user.UserID, nil
}

// RunPeriodically calls Run on every tick until ctx is done - intended to
// be started as its own background goroutine (see cmd/main.go).
func (s *ReconciliationService) RunPeriodically(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Run(ctx); err != nil {
				log.Printf("reconciliation sweep failed: %v", err)
			}
		}
	}
}
