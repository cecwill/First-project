package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/provider"
	"github.com/jackc/pgx/v5"
)

// fakeProvider implements provider.Provider - only Name and
// SearchPaidTransactions are exercised by ReconciliationService, the rest
// are unused stubs to satisfy the interface.
type fakeProvider struct {
	name         string
	transactions []provider.PaymentEvent
	searchErr    error
}

func (f *fakeProvider) Name() string { return f.name }

func (f *fakeProvider) CreateVirtualAccount(ctx context.Context, params provider.CreateVirtualAccountParams) (*provider.VirtualAccount, error) {
	return nil, errors.New("not implemented in fakeProvider")
}

func (f *fakeProvider) VerifyTransaction(ctx context.Context, paymentReference string) (*provider.PaymentEvent, error) {
	return nil, errors.New("not implemented in fakeProvider")
}

func (f *fakeProvider) SearchPaidTransactions(ctx context.Context, from, to time.Time) ([]provider.PaymentEvent, error) {
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return f.transactions, nil
}

func (f *fakeProvider) SignatureHeader() string { return "" }

func (f *fakeProvider) VerifyWebhookSignature(body []byte, signature string) bool { return false }

func (f *fakeProvider) ParseWebhookEvent(body []byte) (*provider.PaymentEvent, error) {
	return nil, errors.New("not implemented in fakeProvider")
}

type creditCall struct {
	paymentReference, accountReference, providerName string
	amount                                           float64
}

type fakeDepositCrediter struct {
	err   error
	calls []creditCall
}

func (f *fakeDepositCrediter) CreditDeposit(ctx context.Context, paymentReference, accountReference, providerName string, amount float64) error {
	f.calls = append(f.calls, creditCall{paymentReference, accountReference, providerName, amount})
	return f.err
}

func paidEvent(reference, accountReference string, amount float64, status provider.PaymentStatus) provider.PaymentEvent {
	return provider.PaymentEvent{
		PaymentReference: reference,
		AccountReference: accountReference,
		Amount:           amount,
		Status:           status,
	}
}

// paidEventByEmail mirrors paidEvent for the Monnify search-sweep case,
// which carries CustomerEmail instead of AccountReference - see
// provider.PaymentEvent's own doc comment.
func paidEventByEmail(reference, customerEmail string, amount float64, status provider.PaymentStatus) provider.PaymentEvent {
	return provider.PaymentEvent{
		PaymentReference: reference,
		CustomerEmail:    customerEmail,
		Amount:           amount,
		Status:           status,
	}
}

type fakeUserByEmailFinder struct {
	byEmail map[string]*model.User
}

func (f *fakeUserByEmailFinder) GetByEmail(ctx context.Context, email string) (*model.User, error) {
	user, ok := f.byEmail[email]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	return user, nil
}

func TestReconciliationService_Run_CreditsEveryPaidTransactionFound(t *testing.T) {
	crediter := &fakeDepositCrediter{}
	monnify := &fakeProvider{name: "monnify", transactions: []provider.PaymentEvent{
		paidEvent("ref-1", "user-1", 5000, provider.StatusPaid),
		paidEvent("ref-2", "user-2", 7500, provider.StatusPaid),
	}}
	svc := &ReconciliationService{webhooks: crediter, providers: []provider.Provider{monnify}, lookback: defaultLookback}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(crediter.calls) != 2 {
		t.Fatalf("CreditDeposit calls = %d, want 2", len(crediter.calls))
	}
	if crediter.calls[0] != (creditCall{"ref-1", "user-1", "monnify", 5000}) {
		t.Errorf("call[0] = %+v, want {ref-1 user-1 monnify 5000}", crediter.calls[0])
	}
}

func TestReconciliationService_Run_SkipsNonPaidTransactions(t *testing.T) {
	crediter := &fakeDepositCrediter{}
	monnify := &fakeProvider{name: "monnify", transactions: []provider.PaymentEvent{
		paidEvent("ref-1", "user-1", 5000, provider.StatusPending),
	}}
	svc := &ReconciliationService{webhooks: crediter, providers: []provider.Provider{monnify}, lookback: defaultLookback}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(crediter.calls) != 0 {
		t.Errorf("CreditDeposit calls = %d, want 0 for a non-PAID transaction", len(crediter.calls))
	}
}

// TestReconciliationService_Run_OneFailureDoesNotAbortTheSweep guards the
// specific behavior that makes reconciliation resilient: a bad record
// (e.g. an account this service can no longer resolve) shouldn't stop
// every other transaction in the same sweep from being reconciled.
func TestReconciliationService_Run_OneFailureDoesNotAbortTheSweep(t *testing.T) {
	crediter := &fakeDepositCrediter{err: errors.New("account not found")}
	monnify := &fakeProvider{name: "monnify", transactions: []provider.PaymentEvent{
		paidEvent("ref-1", "user-1", 5000, provider.StatusPaid),
		paidEvent("ref-2", "user-2", 7500, provider.StatusPaid),
	}}
	svc := &ReconciliationService{webhooks: crediter, providers: []provider.Provider{monnify}, lookback: defaultLookback}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v, want nil - a per-transaction credit failure is logged, not propagated", err)
	}
	if len(crediter.calls) != 2 {
		t.Errorf("CreditDeposit calls = %d, want 2 - both transactions should still be attempted", len(crediter.calls))
	}
}

func TestReconciliationService_Run_SearchFailurePropagates(t *testing.T) {
	crediter := &fakeDepositCrediter{}
	monnify := &fakeProvider{name: "monnify", searchErr: errors.New("monnify unavailable")}
	svc := &ReconciliationService{webhooks: crediter, providers: []provider.Provider{monnify}, lookback: defaultLookback}

	if err := svc.Run(context.Background()); err == nil {
		t.Fatal("Run() error = nil, want an error when Monnify's search itself fails")
	}
}

// TestReconciliationService_Run_SweepsEveryProvider guards the reason this
// service takes a slice of providers instead of a single one: a depositor
// can fund either their Monnify or Paystack virtual account, so a missed
// webhook could be sitting on either provider's side.
func TestReconciliationService_Run_SweepsEveryProvider(t *testing.T) {
	crediter := &fakeDepositCrediter{}
	monnify := &fakeProvider{name: "monnify", transactions: []provider.PaymentEvent{
		paidEvent("ref-1", "user-1", 5000, provider.StatusPaid),
	}}
	paystack := &fakeProvider{name: "paystack", transactions: []provider.PaymentEvent{
		paidEvent("ref-2", "user-2", 7500, provider.StatusPaid),
	}}
	svc := &ReconciliationService{webhooks: crediter, providers: []provider.Provider{monnify, paystack}, lookback: defaultLookback}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(crediter.calls) != 2 {
		t.Fatalf("CreditDeposit calls = %d, want 2 - one from each provider", len(crediter.calls))
	}

	gotProviders := map[string]bool{crediter.calls[0].providerName: true, crediter.calls[1].providerName: true}
	if !gotProviders["monnify"] || !gotProviders["paystack"] {
		t.Errorf("providers credited = %v, want both monnify and paystack", gotProviders)
	}
}

// TestReconciliationService_Run_OneProviderFailureDoesNotStopOthers mirrors
// OneFailureDoesNotAbortTheSweep at the provider level: one provider's
// search API being down shouldn't stop the others from being reconciled.
func TestReconciliationService_Run_OneProviderFailureDoesNotStopOthers(t *testing.T) {
	crediter := &fakeDepositCrediter{}
	monnify := &fakeProvider{name: "monnify", searchErr: errors.New("monnify unavailable")}
	paystack := &fakeProvider{name: "paystack", transactions: []provider.PaymentEvent{
		paidEvent("ref-1", "user-1", 5000, provider.StatusPaid),
	}}
	svc := &ReconciliationService{webhooks: crediter, providers: []provider.Provider{monnify, paystack}, lookback: defaultLookback}

	if err := svc.Run(context.Background()); err == nil {
		t.Fatal("Run() error = nil, want an error reported for monnify's failed sweep")
	}
	if len(crediter.calls) != 1 {
		t.Errorf("CreditDeposit calls = %d, want 1 - paystack's sweep should still complete", len(crediter.calls))
	}
}

// TestReconciliationService_Run_ResolvesAccountReferenceFromCustomerEmail
// guards the actual fix: Monnify's search sweep has no AccountReference
// to give CreditDeposit directly (see provider.PaymentEvent's own doc
// comment) - this proves the email it does carry gets resolved to the
// right user ID before crediting.
func TestReconciliationService_Run_ResolvesAccountReferenceFromCustomerEmail(t *testing.T) {
	crediter := &fakeDepositCrediter{}
	monnify := &fakeProvider{name: "monnify", transactions: []provider.PaymentEvent{
		paidEventByEmail("ref-1", "depositor@example.com", 5000, provider.StatusPaid),
	}}
	users := &fakeUserByEmailFinder{byEmail: map[string]*model.User{
		"depositor@example.com": {UserID: "user-1"},
	}}
	svc := &ReconciliationService{webhooks: crediter, providers: []provider.Provider{monnify}, users: users, lookback: defaultLookback}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(crediter.calls) != 1 || crediter.calls[0].accountReference != "user-1" {
		t.Fatalf("calls = %+v, want one credit with accountReference resolved to user-1", crediter.calls)
	}
}

// TestReconciliationService_Run_UnresolvableCustomerEmailIsSkippedNotCredited
// guards the other half: an email that doesn't match any known user
// (e.g. a stale/edited email on Monnify's side) must not block the rest
// of the sweep, and must never fall through to crediting nothing.
func TestReconciliationService_Run_UnresolvableCustomerEmailIsSkippedNotCredited(t *testing.T) {
	crediter := &fakeDepositCrediter{}
	monnify := &fakeProvider{name: "monnify", transactions: []provider.PaymentEvent{
		paidEventByEmail("ref-1", "unknown@example.com", 5000, provider.StatusPaid),
		paidEvent("ref-2", "user-2", 7500, provider.StatusPaid),
	}}
	users := &fakeUserByEmailFinder{byEmail: map[string]*model.User{}}
	svc := &ReconciliationService{webhooks: crediter, providers: []provider.Provider{monnify}, users: users, lookback: defaultLookback}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v, want nil - an unresolvable email is logged, not propagated", err)
	}
	if len(crediter.calls) != 1 || crediter.calls[0].paymentReference != "ref-2" {
		t.Fatalf("calls = %+v, want only ref-2 credited - ref-1's unresolvable email should be skipped, not crash the sweep", crediter.calls)
	}
}
