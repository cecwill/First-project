package service

import (
	"context"
	"testing"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
)

// fakeTransactionFinder reuses the fakeTransactionRecorder's created slice
// as its lookup source, plus a byReference map for idempotency-replay tests
// - GetByReference is the only method OrderPaymentService needs.
type fakeTransactionFinder struct {
	byReference map[string]*model.Transaction
}

func (f *fakeTransactionFinder) GetByReference(ctx context.Context, reference string) (*model.Transaction, error) {
	txn, ok := f.byReference[reference]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	return txn, nil
}

func TestOrderPaymentService_Capture_Success(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{
		"user-1": {WalletID: "wallet-1", UserID: "user-1"},
	}}
	debiter := &fakeWalletDebiter{balanceBefore: 5000, balanceAfter: 3500}
	transactions := &fakeTransactionRecorder{}
	finder := &fakeTransactionFinder{byReference: map[string]*model.Transaction{}}
	svc := &OrderPaymentService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		finder: finder, db: &fakeTxBeginner{},
	}

	result, err := svc.Capture(context.Background(), "user-1", "order-1", 150000)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}

	if result.Status != CaptureStatusCaptured {
		t.Errorf("Status = %v, want CaptureStatusCaptured", result.Status)
	}
	if result.BalanceAfterCents != 350000 {
		t.Errorf("BalanceAfterCents = %d, want 350000", result.BalanceAfterCents)
	}
	if debiter.calls != 1 {
		t.Errorf("debit calls = %d, want 1", debiter.calls)
	}
	if len(transactions.created) != 1 {
		t.Fatalf("transactions created = %d, want 1", len(transactions.created))
	}
	created := transactions.created[0]
	if created.ServiceType != "order" || created.ServiceReference != "order-1" {
		t.Errorf("ServiceType/ServiceReference = %q/%q, want order/order-1", created.ServiceType, created.ServiceReference)
	}
	if created.Reference != "order:order-1" {
		t.Errorf("Reference = %q, want order:order-1", created.Reference)
	}
}

func TestOrderPaymentService_Capture_InsufficientBalance(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{
		"user-1": {WalletID: "wallet-1", UserID: "user-1"},
	}}
	debiter := &fakeWalletDebiter{err: repository.ErrInsufficientBalance}
	transactions := &fakeTransactionRecorder{}
	finder := &fakeTransactionFinder{byReference: map[string]*model.Transaction{}}
	svc := &OrderPaymentService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		finder: finder, db: &fakeTxBeginner{},
	}

	result, err := svc.Capture(context.Background(), "user-1", "order-1", 150000)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}

	if result.Status != CaptureStatusInsufficientBalance {
		t.Errorf("Status = %v, want CaptureStatusInsufficientBalance", result.Status)
	}
	if len(transactions.created) != 0 {
		t.Errorf("transactions created = %d, want 0 (no debit on failure)", len(transactions.created))
	}
}

func TestOrderPaymentService_Capture_WalletNotFound(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{}}
	debiter := &fakeWalletDebiter{}
	transactions := &fakeTransactionRecorder{}
	finder := &fakeTransactionFinder{byReference: map[string]*model.Transaction{}}
	svc := &OrderPaymentService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		finder: finder, db: &fakeTxBeginner{},
	}

	result, err := svc.Capture(context.Background(), "user-unknown", "order-1", 150000)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}

	if result.Status != CaptureStatusWalletNotFound {
		t.Errorf("Status = %v, want CaptureStatusWalletNotFound", result.Status)
	}
	if debiter.calls != 0 {
		t.Errorf("debit calls = %d, want 0 (no wallet to debit)", debiter.calls)
	}
}

func TestOrderPaymentService_Capture_IdempotentReplay(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{
		"user-1": {WalletID: "wallet-1", UserID: "user-1"},
	}}
	debiter := &fakeWalletDebiter{balanceBefore: 5000, balanceAfter: 3500}
	transactions := &fakeTransactionRecorder{}
	finder := &fakeTransactionFinder{byReference: map[string]*model.Transaction{
		"order:order-1": {TransactionID: "txn-existing", BalanceAfter: 3500},
	}}
	svc := &OrderPaymentService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		finder: finder, db: &fakeTxBeginner{},
	}

	result, err := svc.Capture(context.Background(), "user-1", "order-1", 150000)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}

	if result.Status != CaptureStatusCaptured || result.TransactionID != "txn-existing" {
		t.Errorf("result = %+v, want the original captured transaction returned, not a new debit", result)
	}
	if debiter.calls != 0 {
		t.Errorf("debit calls = %d, want 0 (idempotent replay must not debit again)", debiter.calls)
	}
	if len(transactions.created) != 0 {
		t.Errorf("transactions created = %d, want 0 (idempotent replay must not record a new transaction)", len(transactions.created))
	}
}
