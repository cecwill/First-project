package service

import (
	"context"
	"testing"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// fakeVirtualAccountFinder is keyed by "userID/PROVIDER" - matching
// GetByUserIDAndProvider's two-part lookup key now that a user has one
// account per provider, not a single account overall.
type fakeVirtualAccountFinder struct {
	byUserIDAndProvider map[string]*model.VirtualAccount
}

func (f *fakeVirtualAccountFinder) GetByUserIDAndProvider(ctx context.Context, userID, providerName string) (*model.VirtualAccount, error) {
	a, ok := f.byUserIDAndProvider[userID+"/"+providerName]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	return a, nil
}

type fakeWalletCrediter struct {
	err                         error
	balanceBefore, balanceAfter float64
	calls                       int
}

func (f *fakeWalletCrediter) Credit(ctx context.Context, tx pgx.Tx, walletID string, amount float64) (float64, float64, error) {
	f.calls++
	if f.err != nil {
		return 0, 0, f.err
	}
	return f.balanceBefore, f.balanceAfter, nil
}

// errorTransactionRecorder is a separate fake from fakeTransactionRecorder
// (which always succeeds) specifically to test CreditDeposit's handling of
// a unique-constraint-violation race.
type errorTransactionRecorder struct {
	err     error
	created []*model.Transaction
}

func (f *errorTransactionRecorder) Create(ctx context.Context, tx pgx.Tx, txn *model.Transaction) error {
	if f.err != nil {
		return f.err
	}
	f.created = append(f.created, txn)
	return nil
}

func newTestWebhookService(
	finder *fakeTransactionFinder,
	recorder interface {
		Create(ctx context.Context, tx pgx.Tx, txn *model.Transaction) error
	},
	accounts *fakeVirtualAccountFinder,
	wallets *fakeWalletFinder,
	crediter *fakeWalletCrediter,
) *WebhookService {
	return &WebhookService{
		finder:   finder,
		recorder: recorder,
		wallets:  wallets,
		crediter: crediter,
		accounts: accounts,
		db:       &fakeTxBeginner{},
	}
}

func TestWebhookService_CreditDeposit_IdempotentReplayDoesNotCreditAgain(t *testing.T) {
	crediter := &fakeWalletCrediter{}
	svc := newTestWebhookService(
		&fakeTransactionFinder{byReference: map[string]*model.Transaction{
			"ref-1": {TransactionID: "existing-txn"},
		}},
		&fakeTransactionRecorder{},
		&fakeVirtualAccountFinder{}, &fakeWalletFinder{}, crediter,
	)

	err := svc.CreditDeposit(context.Background(), "ref-1", "user-1", "monnify", 5000)
	if err != nil {
		t.Fatalf("CreditDeposit: %v", err)
	}
	if crediter.calls != 0 {
		t.Errorf("credit calls = %d, want 0 for an already-recorded reference", crediter.calls)
	}
}

func TestWebhookService_CreditDeposit_Success(t *testing.T) {
	crediter := &fakeWalletCrediter{balanceBefore: 1000, balanceAfter: 6000}
	recorder := &fakeTransactionRecorder{}
	svc := newTestWebhookService(
		&fakeTransactionFinder{byReference: map[string]*model.Transaction{}},
		recorder,
		&fakeVirtualAccountFinder{byUserIDAndProvider: map[string]*model.VirtualAccount{
			"user-1/MONNIFY": {UserID: "user-1", ProviderAccountID: "monnify-acct-1"},
		}},
		&fakeWalletFinder{byUserID: map[string]*model.Wallet{
			"user-1": {WalletID: "wallet-1", UserID: "user-1"},
		}},
		crediter,
	)

	err := svc.CreditDeposit(context.Background(), "ref-1", "user-1", "monnify", 5000)
	if err != nil {
		t.Fatalf("CreditDeposit: %v", err)
	}
	if crediter.calls != 1 {
		t.Fatalf("credit calls = %d, want 1", crediter.calls)
	}
	if len(recorder.created) != 1 {
		t.Fatalf("transactions created = %d, want 1", len(recorder.created))
	}
	txn := recorder.created[0]
	if txn.ServiceType != "deposit" || txn.ServiceReference != "ref-1" {
		t.Errorf("ServiceType/ServiceReference = %q/%q, want deposit/ref-1", txn.ServiceType, txn.ServiceReference)
	}
	if txn.PaymentProvider != "MONNIFY" {
		t.Errorf("PaymentProvider = %q, want MONNIFY (uppercased)", txn.PaymentProvider)
	}
	if txn.Amount != 500000 {
		t.Errorf("Amount = %d, want 500000 (5000.00 in cents)", txn.Amount)
	}
	if txn.WalletID != "wallet-1" {
		t.Errorf("WalletID = %q, want wallet-1", txn.WalletID)
	}
}

// TestWebhookService_CreditDeposit_LooksUpTheRightProviderAccount guards
// the core multi-provider correctness property: a user has separate
// accounts per provider, and crediting must resolve the one the payment
// actually funded, not just any account belonging to that user.
func TestWebhookService_CreditDeposit_LooksUpTheRightProviderAccount(t *testing.T) {
	crediter := &fakeWalletCrediter{balanceBefore: 1000, balanceAfter: 6000}
	recorder := &fakeTransactionRecorder{}
	svc := newTestWebhookService(
		&fakeTransactionFinder{byReference: map[string]*model.Transaction{}},
		recorder,
		&fakeVirtualAccountFinder{byUserIDAndProvider: map[string]*model.VirtualAccount{
			"user-1/MONNIFY":  {UserID: "user-1", ProviderAccountID: "monnify-acct"},
			"user-1/PAYSTACK": {UserID: "user-1", ProviderAccountID: "paystack-acct"},
		}},
		&fakeWalletFinder{byUserID: map[string]*model.Wallet{
			"user-1": {WalletID: "wallet-1", UserID: "user-1"},
		}},
		crediter,
	)

	if err := svc.CreditDeposit(context.Background(), "ref-1", "user-1", "paystack", 5000); err != nil {
		t.Fatalf("CreditDeposit: %v", err)
	}
	if len(recorder.created) != 1 || recorder.created[0].ProviderAccountID != "paystack-acct" {
		t.Errorf("recorded transaction used ProviderAccountID %q, want paystack-acct", recorder.created[0].ProviderAccountID)
	}
	if recorder.created[0].PaymentProvider != "PAYSTACK" {
		t.Errorf("PaymentProvider = %q, want PAYSTACK", recorder.created[0].PaymentProvider)
	}
}

func TestWebhookService_CreditDeposit_ConcurrentDuplicateRaceIsNotAnError(t *testing.T) {
	crediter := &fakeWalletCrediter{balanceBefore: 1000, balanceAfter: 6000}
	uniqueViolation := &pgconn.PgError{Code: uniqueViolationCode}
	recorder := &errorTransactionRecorder{err: uniqueViolation}
	svc := newTestWebhookService(
		&fakeTransactionFinder{byReference: map[string]*model.Transaction{}},
		recorder,
		&fakeVirtualAccountFinder{byUserIDAndProvider: map[string]*model.VirtualAccount{
			"user-1/MONNIFY": {UserID: "user-1"},
		}},
		&fakeWalletFinder{byUserID: map[string]*model.Wallet{
			"user-1": {WalletID: "wallet-1", UserID: "user-1"},
		}},
		crediter,
	)

	// A concurrent delivery/sweep racing the INSERT, not a provider
	// interaction - CreditDeposit trusts its caller already confirmed
	// PAID, so no verification step is exercised here.
	err := svc.CreditDeposit(context.Background(), "ref-1", "user-1", "monnify", 5000)
	if err != nil {
		t.Fatalf("CreditDeposit: %v, want nil - a unique-violation race is a successful no-op, not an error", err)
	}
}

func TestWebhookService_CreditDeposit_AccountNotFoundIsAnError(t *testing.T) {
	svc := newTestWebhookService(
		&fakeTransactionFinder{byReference: map[string]*model.Transaction{}},
		&fakeTransactionRecorder{},
		&fakeVirtualAccountFinder{byUserIDAndProvider: map[string]*model.VirtualAccount{}},
		&fakeWalletFinder{}, &fakeWalletCrediter{},
	)

	err := svc.CreditDeposit(context.Background(), "ref-1", "unknown-user", "monnify", 5000)
	if err == nil {
		t.Fatal("CreditDeposit() error = nil, want an error when no virtual account matches accountReference/provider")
	}
}
