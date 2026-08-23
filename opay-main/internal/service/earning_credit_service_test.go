package service

import (
	"context"
	"errors"
	"testing"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// fakeTransactionStore implements both transactionRecorder and
// transactionFinder - EarningCreditService.Credit needs GetByReference for
// its idempotency pre-check as well as Create, unlike
// TripSettlementService/OrderPaymentService's fakes, which only ever need
// one or the other in their own tests.
type fakeTransactionStore struct {
	existing  *model.Transaction
	createErr error
	uniqueErr error // if set, Create fails as if a concurrent insert won the race
	created   []*model.Transaction
}

func (f *fakeTransactionStore) GetByReference(ctx context.Context, reference string) (*model.Transaction, error) {
	if f.existing != nil && f.existing.Reference == reference {
		return f.existing, nil
	}
	return nil, pgx.ErrNoRows
}

func (f *fakeTransactionStore) Create(ctx context.Context, tx pgx.Tx, txn *model.Transaction) error {
	if f.uniqueErr != nil {
		return f.uniqueErr
	}
	if f.createErr != nil {
		return f.createErr
	}
	txn.TransactionID = "txn-" + txn.ServiceReference
	f.created = append(f.created, txn)
	return nil
}

type fakeWalletGetOrCreator struct {
	wallet *model.Wallet
	err    error
	calls  []string // userID:ownerType
}

func (f *fakeWalletGetOrCreator) GetOrCreateWalletTx(ctx context.Context, tx pgx.Tx, userID, ownerType string) (*model.Wallet, error) {
	f.calls = append(f.calls, userID+":"+ownerType)
	if f.err != nil {
		return nil, f.err
	}
	if f.wallet != nil {
		return f.wallet, nil
	}
	return &model.Wallet{WalletID: "wallet-" + userID, UserID: userID, OwnerType: ownerType}, nil
}

type fakeEarningWalletCrediter struct {
	balanceBefore, balanceAfter float64
	err                         error
	calls                       int
}

func (f *fakeEarningWalletCrediter) Credit(ctx context.Context, tx pgx.Tx, walletID string, amount float64) (float64, float64, error) {
	f.calls++
	if f.err != nil {
		return 0, 0, f.err
	}
	return f.balanceBefore, f.balanceAfter, nil
}

type fakeCommissionLedger struct {
	created []*model.CommissionLedgerEntry
	err     error
}

func (f *fakeCommissionLedger) CreateTx(ctx context.Context, tx pgx.Tx, entry *model.CommissionLedgerEntry) error {
	if f.err != nil {
		return f.err
	}
	f.created = append(f.created, entry)
	return nil
}

func newTestEarningCreditService(
	wallets *fakeWalletGetOrCreator,
	crediter *fakeEarningWalletCrediter,
	store *fakeTransactionStore,
	ledger *fakeCommissionLedger,
	split *fakeSplitRuleFinder,
	publisher *fakePublisher,
) *EarningCreditService {
	return &EarningCreditService{
		wallets: wallets, crediter: crediter, transactions: store, finder: store,
		ledger: ledger, split: &SplitService{rules: split}, db: &fakeTxBeginner{}, publisher: publisher,
	}
}

func TestEarningCreditService_Credit_Success(t *testing.T) {
	wallets := &fakeWalletGetOrCreator{}
	crediter := &fakeEarningWalletCrediter{balanceBefore: 0, balanceAfter: 850}
	store := &fakeTransactionStore{}
	ledger := &fakeCommissionLedger{}
	split := &fakeSplitRuleFinder{rule: &model.SplitRule{SplitRuleID: "rule-1", PlatformCommissionBP: 1500}}
	publisher := &fakePublisher{}
	svc := newTestEarningCreditService(wallets, crediter, store, ledger, split, publisher)

	err := svc.Credit(context.Background(), model.OwnerTypeRestaurant, "restaurant-1", "order_earning", "order-1", 100000)
	if err != nil {
		t.Fatalf("Credit: %v", err)
	}

	if len(wallets.calls) != 2 || wallets.calls[0] != "restaurant-1:RESTAURANT" || wallets.calls[1] != model.PlatformSentinelUserID+":PLATFORM" {
		t.Errorf("wallet get-or-create calls = %v, want restaurant-1:RESTAURANT then the PLATFORM sentinel", wallets.calls)
	}
	if crediter.calls != 2 {
		t.Errorf("credit calls = %d, want 2 (earner + platform)", crediter.calls)
	}
	if len(store.created) != 2 {
		t.Fatalf("transactions created = %d, want 2 (earner + platform)", len(store.created))
	}
	txn := store.created[0]
	if txn.Amount != 85000 {
		t.Errorf("transaction Amount = %d, want 85000 (net of 15%% commission)", txn.Amount)
	}
	if txn.ServiceReference != "order-1" || txn.ServiceType != "order_earning" {
		t.Errorf("transaction service_type/reference = %s/%s, want order_earning/order-1", txn.ServiceType, txn.ServiceReference)
	}
	platformTxn := store.created[1]
	if platformTxn.Amount != 15000 {
		t.Errorf("platform transaction Amount = %d, want 15000 (the 15%% commission)", platformTxn.Amount)
	}
	if platformTxn.ServiceReference != "order-1:platform_commission" || platformTxn.Reference != "order_earning:order-1:earning:platform_commission" {
		t.Errorf("platform transaction reference/service_reference = %s/%s, want distinct suffixed values", platformTxn.Reference, platformTxn.ServiceReference)
	}
	if len(ledger.created) != 1 {
		t.Fatalf("ledger entries created = %d, want 1", len(ledger.created))
	}
	entry := ledger.created[0]
	if entry.CommissionAmountCents != 15000 || entry.NetAmountCents != 85000 {
		t.Errorf("ledger split = commission %d / net %d, want 15000 / 85000", entry.CommissionAmountCents, entry.NetAmountCents)
	}
	if len(publisher.published) != 1 || publisher.published[0].subject != "restaurant.earning.credited" {
		t.Fatalf("published = %+v, want one restaurant.earning.credited", publisher.published)
	}
}

// TestEarningCreditService_Credit_ZeroCommission_SkipsPlatformWallet guards
// the default, pre-configuration state (no split_rules row matched -
// see SplitService's own doc comment on defaultPlatformCommissionBP):
// there's nothing to move into the PLATFORM wallet, so it must not be
// touched at all - not even a zero-amount credit/transaction.
func TestEarningCreditService_Credit_ZeroCommission_SkipsPlatformWallet(t *testing.T) {
	wallets := &fakeWalletGetOrCreator{}
	crediter := &fakeEarningWalletCrediter{balanceBefore: 0, balanceAfter: 1500}
	store := &fakeTransactionStore{}
	ledger := &fakeCommissionLedger{}
	split := &fakeSplitRuleFinder{} // no rule -> defaultPlatformCommissionBP (0)
	publisher := &fakePublisher{}
	svc := newTestEarningCreditService(wallets, crediter, store, ledger, split, publisher)

	err := svc.Credit(context.Background(), model.OwnerTypeDriver, "driver-1", "trip_earning", "trip-1", 150000)
	if err != nil {
		t.Fatalf("Credit: %v", err)
	}

	if len(wallets.calls) != 1 || wallets.calls[0] != "driver-1:DRIVER" {
		t.Errorf("wallet get-or-create calls = %v, want only driver-1:DRIVER (no PLATFORM wallet touched)", wallets.calls)
	}
	if crediter.calls != 1 {
		t.Errorf("credit calls = %d, want 1 (earner only)", crediter.calls)
	}
	if len(store.created) != 1 {
		t.Fatalf("transactions created = %d, want 1 (earner only)", len(store.created))
	}
}

func TestEarningCreditService_Credit_AlreadyProcessedIsNoop(t *testing.T) {
	wallets := &fakeWalletGetOrCreator{}
	crediter := &fakeEarningWalletCrediter{}
	store := &fakeTransactionStore{existing: &model.Transaction{Reference: "trip_earning:trip-1:earning"}}
	ledger := &fakeCommissionLedger{}
	split := &fakeSplitRuleFinder{}
	publisher := &fakePublisher{}
	svc := newTestEarningCreditService(wallets, crediter, store, ledger, split, publisher)

	err := svc.Credit(context.Background(), model.OwnerTypeDriver, "driver-1", "trip_earning", "trip-1", 150000)
	if err != nil {
		t.Fatalf("Credit: %v", err)
	}

	if len(wallets.calls) != 0 {
		t.Error("wallet touched on an already-processed reference - want a pure no-op")
	}
	if crediter.calls != 0 {
		t.Error("credit attempted on an already-processed reference")
	}
	if len(publisher.published) != 0 {
		t.Error("earning.credited republished for an already-processed reference")
	}
}

func TestEarningCreditService_Credit_LosesRaceToUniqueViolationIsNoop(t *testing.T) {
	wallets := &fakeWalletGetOrCreator{}
	crediter := &fakeEarningWalletCrediter{}
	store := &fakeTransactionStore{uniqueErr: &pgconn.PgError{Code: uniqueViolationCode}}
	ledger := &fakeCommissionLedger{}
	split := &fakeSplitRuleFinder{}
	publisher := &fakePublisher{}
	svc := newTestEarningCreditService(wallets, crediter, store, ledger, split, publisher)

	err := svc.Credit(context.Background(), model.OwnerTypeDriver, "driver-1", "trip_earning", "trip-1", 150000)
	if err != nil {
		t.Fatalf("Credit() error = %v, want nil (race loser treated as already-processed)", err)
	}
	if len(ledger.created) != 0 {
		t.Error("ledger entry recorded despite losing the insert race")
	}
}

func TestEarningCreditService_Credit_WalletCreationFailurePropagates(t *testing.T) {
	wallets := &fakeWalletGetOrCreator{err: errors.New("db error")}
	crediter := &fakeEarningWalletCrediter{}
	store := &fakeTransactionStore{}
	ledger := &fakeCommissionLedger{}
	split := &fakeSplitRuleFinder{}
	publisher := &fakePublisher{}
	svc := newTestEarningCreditService(wallets, crediter, store, ledger, split, publisher)

	err := svc.Credit(context.Background(), model.OwnerTypeDriver, "driver-1", "trip_earning", "trip-1", 150000)
	if err == nil {
		t.Fatal("Credit() error = nil, want an error when wallet get-or-create fails")
	}
	if len(store.created) != 0 {
		t.Error("transaction recorded despite wallet creation failing")
	}
}
