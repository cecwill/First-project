package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/JpEbuka/opay/internal/events"
	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
)

// fakeTx embeds a nil pgx.Tx so it structurally satisfies the (large)
// interface - only Commit/Rollback are ever actually called by
// TripSettlementService, so those are the only methods overridden; any
// other method would panic if called, which never happens on this path.
type fakeTx struct {
	pgx.Tx
	committed, rolledBack bool
}

func (f *fakeTx) Commit(ctx context.Context) error   { f.committed = true; return nil }
func (f *fakeTx) Rollback(ctx context.Context) error { f.rolledBack = true; return nil }

type fakeTxBeginner struct {
	tx *fakeTx
}

func (f *fakeTxBeginner) Begin(ctx context.Context) (pgx.Tx, error) {
	f.tx = &fakeTx{}
	return f.tx, nil
}

type fakeWalletFinder struct {
	byUserID map[string]*model.Wallet
}

func (f *fakeWalletFinder) GetByUserID(ctx context.Context, userID string) (*model.Wallet, error) {
	w, ok := f.byUserID[userID]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	return w, nil
}

type fakeWalletDebiter struct {
	err                         error
	balanceBefore, balanceAfter float64
	calls                       int
}

func (f *fakeWalletDebiter) Debit(ctx context.Context, tx pgx.Tx, walletID string, amount float64) (float64, float64, error) {
	f.calls++
	if f.err != nil {
		return 0, 0, f.err
	}
	return f.balanceBefore, f.balanceAfter, nil
}

type fakeTransactionRecorder struct {
	created []*model.Transaction
}

func (f *fakeTransactionRecorder) Create(ctx context.Context, tx pgx.Tx, txn *model.Transaction) error {
	f.created = append(f.created, txn)
	return nil
}

type publishedMsg struct {
	subject string
	payload any
}

type fakePublisher struct {
	published []publishedMsg
}

func (f *fakePublisher) Publish(subject string, payload any) error {
	f.published = append(f.published, publishedMsg{subject, payload})
	return nil
}

func tripCompletedPayload(t *testing.T, id, riderID string, fareCents int64) []byte {
	t.Helper()
	data, err := json.Marshal(events.TripCompletedEvent{ID: id, RiderID: riderID, FareCents: fareCents})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return data
}

func tripCompletedPayloadWithDriver(t *testing.T, id, riderID, driverID string, fareCents int64) []byte {
	t.Helper()
	data, err := json.Marshal(events.TripCompletedEvent{ID: id, RiderID: riderID, DriverID: driverID, FareCents: fareCents})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return data
}

type fakeEarningCrediterCall struct {
	ownerType, earnerUserID, serviceType, reference string
	grossAmountCents                                int64
}

type fakeEarningCrediter struct {
	err   error
	calls []fakeEarningCrediterCall
}

func (f *fakeEarningCrediter) Credit(ctx context.Context, ownerType, earnerUserID, serviceType, reference string, grossAmountCents int64) error {
	f.calls = append(f.calls, fakeEarningCrediterCall{ownerType, earnerUserID, serviceType, reference, grossAmountCents})
	return f.err
}

func TestTripSettlementService_Handle_Success(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{
		"rider-1": {WalletID: "wallet-1", UserID: "rider-1"},
	}}
	debiter := &fakeWalletDebiter{balanceBefore: 5000, balanceAfter: 3500}
	transactions := &fakeTransactionRecorder{}
	publisher := &fakePublisher{}
	svc := &TripSettlementService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		db: &fakeTxBeginner{}, publisher: publisher,
	}

	err := svc.Handle(context.Background(), tripCompletedPayload(t, "trip-1", "rider-1", 150000))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if debiter.calls != 1 {
		t.Errorf("debit calls = %d, want 1", debiter.calls)
	}
	if len(transactions.created) != 1 {
		t.Fatalf("transactions created = %d, want 1", len(transactions.created))
	}
	if transactions.created[0].ServiceReference != "trip-1" {
		t.Errorf("transaction ServiceReference = %q, want trip-1", transactions.created[0].ServiceReference)
	}
	if len(publisher.published) != 1 || publisher.published[0].subject != events.SubjectPaymentCompleted {
		t.Fatalf("published = %+v, want one payment.completed", publisher.published)
	}
}

func TestTripSettlementService_Handle_InsufficientBalance(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{
		"rider-1": {WalletID: "wallet-1", UserID: "rider-1"},
	}}
	debiter := &fakeWalletDebiter{err: repository.ErrInsufficientBalance}
	transactions := &fakeTransactionRecorder{}
	publisher := &fakePublisher{}
	svc := &TripSettlementService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		db: &fakeTxBeginner{}, publisher: publisher,
	}

	err := svc.Handle(context.Background(), tripCompletedPayload(t, "trip-1", "rider-1", 150000))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if len(transactions.created) != 0 {
		t.Errorf("transactions created = %d, want 0 (no debit on failure)", len(transactions.created))
	}
	if len(publisher.published) != 1 || publisher.published[0].subject != events.SubjectPaymentFailed {
		t.Fatalf("published = %+v, want one payment.failed", publisher.published)
	}
}

func TestTripSettlementService_Handle_WalletNotFound(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{}}
	debiter := &fakeWalletDebiter{}
	transactions := &fakeTransactionRecorder{}
	publisher := &fakePublisher{}
	svc := &TripSettlementService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		db: &fakeTxBeginner{}, publisher: publisher,
	}

	err := svc.Handle(context.Background(), tripCompletedPayload(t, "trip-1", "rider-unknown", 150000))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if debiter.calls != 0 {
		t.Errorf("debit calls = %d, want 0 (no wallet to debit)", debiter.calls)
	}
	if len(publisher.published) != 1 || publisher.published[0].subject != events.SubjectPaymentFailed {
		t.Fatalf("published = %+v, want one payment.failed", publisher.published)
	}
}

func TestTripSettlementService_Handle_CreditsDriverEarningOnSuccess(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{
		"rider-1": {WalletID: "wallet-1", UserID: "rider-1"},
	}}
	debiter := &fakeWalletDebiter{balanceBefore: 5000, balanceAfter: 3500}
	transactions := &fakeTransactionRecorder{}
	publisher := &fakePublisher{}
	earnings := &fakeEarningCrediter{}
	svc := &TripSettlementService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		db: &fakeTxBeginner{}, publisher: publisher, earnings: earnings,
	}

	err := svc.Handle(context.Background(), tripCompletedPayloadWithDriver(t, "trip-1", "rider-1", "driver-1", 150000))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if len(earnings.calls) != 1 {
		t.Fatalf("earning credit calls = %d, want 1", len(earnings.calls))
	}
	call := earnings.calls[0]
	if call.ownerType != model.OwnerTypeDriver || call.earnerUserID != "driver-1" {
		t.Errorf("credited %s/%s, want DRIVER/driver-1", call.ownerType, call.earnerUserID)
	}
	if call.serviceType != "trip_earning" || call.reference != "trip-1" {
		t.Errorf("credited service_type/reference = %s/%s, want trip_earning/trip-1", call.serviceType, call.reference)
	}
	if call.grossAmountCents != 150000 {
		t.Errorf("credited gross amount = %d, want 150000 (full fare, split applied downstream)", call.grossAmountCents)
	}
}

func TestTripSettlementService_Handle_NoDriverIDSkipsEarningCredit(t *testing.T) {
	wallets := &fakeWalletFinder{byUserID: map[string]*model.Wallet{
		"rider-1": {WalletID: "wallet-1", UserID: "rider-1"},
	}}
	debiter := &fakeWalletDebiter{balanceBefore: 5000, balanceAfter: 3500}
	transactions := &fakeTransactionRecorder{}
	publisher := &fakePublisher{}
	earnings := &fakeEarningCrediter{}
	svc := &TripSettlementService{
		wallets: wallets, debiter: debiter, transactions: transactions,
		db: &fakeTxBeginner{}, publisher: publisher, earnings: earnings,
	}

	// No DriverID - a trip cancelled before a driver ever matched.
	err := svc.Handle(context.Background(), tripCompletedPayload(t, "trip-1", "rider-1", 150000))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if len(earnings.calls) != 0 {
		t.Errorf("earning credit called with no driver_id on the event - want it skipped")
	}
}

func TestTripSettlementService_Handle_BadPayload(t *testing.T) {
	svc := &TripSettlementService{
		wallets: &fakeWalletFinder{}, debiter: &fakeWalletDebiter{},
		transactions: &fakeTransactionRecorder{}, db: &fakeTxBeginner{}, publisher: &fakePublisher{},
	}

	err := svc.Handle(context.Background(), []byte("not json"))
	if err == nil {
		t.Fatal("Handle() error = nil, want an error for an unparseable payload")
	}
}
