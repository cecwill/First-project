package service

import (
	"context"
	"errors"
	"testing"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeUserFinder struct {
	byID map[string]*model.User
}

func (f *fakeUserFinder) GetByID(ctx context.Context, userID string) (*model.User, error) {
	u, ok := f.byID[userID]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	return u, nil
}

type fakeUserCreator struct {
	err     error
	created []*model.User
}

// CreateTx records the user as given - user.UserID is caller-supplied
// (authentication's own user_id), never generated here, matching the real
// UserRepository since Phase 0's identity-reconciliation fix.
func (f *fakeUserCreator) CreateTx(ctx context.Context, tx pgx.Tx, user *model.User) (*model.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.created = append(f.created, user)
	return user, nil
}

type fakeWalletCreator struct {
	err   error
	calls []string
}

func (f *fakeWalletCreator) CreateWalletTx(ctx context.Context, tx pgx.Tx, userID string) (*model.Wallet, error) {
	f.calls = append(f.calls, userID)
	if f.err != nil {
		return nil, f.err
	}
	return &model.Wallet{WalletID: "wallet-" + userID, UserID: userID}, nil
}

// fakeVirtualAccountProvisioner implements virtualAccountProvisioner -
// providerCount defaults to 1 (single-provider test setups) when left
// unset.
type fakeVirtualAccountProvisioner struct {
	createErr     error
	createCalls   []string
	byUserID      map[string][]*model.VirtualAccount
	providerCount int
}

func (f *fakeVirtualAccountProvisioner) CreateVirtualAccounts(ctx context.Context, userID, accountReference, accountName, customerEmail, customerName string) ([]*model.VirtualAccount, error) {
	f.createCalls = append(f.createCalls, userID)
	if f.createErr != nil {
		return nil, f.createErr
	}
	return []*model.VirtualAccount{{UserID: userID}}, nil
}

func (f *fakeVirtualAccountProvisioner) ListByUserID(ctx context.Context, userID string) ([]*model.VirtualAccount, error) {
	return f.byUserID[userID], nil
}

func (f *fakeVirtualAccountProvisioner) ProviderCount() int {
	if f.providerCount == 0 {
		return 1
	}
	return f.providerCount
}

func TestUserService_ProvisionCustomer_Success(t *testing.T) {
	users := &fakeUserFinder{byID: map[string]*model.User{}}
	userCreator := &fakeUserCreator{}
	walletCreator := &fakeWalletCreator{}
	accounts := &fakeVirtualAccountProvisioner{byUserID: map[string][]*model.VirtualAccount{}}
	txBeginner := &fakeTxBeginner{}
	svc := &UserService{
		users: users, userCreator: userCreator, walletCreator: walletCreator,
		virtualAccount: accounts, db: txBeginner,
	}

	created, _, err := svc.ProvisionCustomer(context.Background(), "user-1", "New", "Customer", "new@example.com", "0800000000")
	if err != nil {
		t.Fatalf("ProvisionCustomer: %v", err)
	}

	if len(userCreator.created) != 1 || userCreator.created[0].UserID != "user-1" {
		t.Fatalf("users created = %v, want one with UserID user-1", userCreator.created)
	}
	if len(walletCreator.calls) != 1 || walletCreator.calls[0] != "user-1" {
		t.Errorf("wallet creation calls = %v, want one for user-1", walletCreator.calls)
	}
	if len(accounts.createCalls) != 1 || accounts.createCalls[0] != "user-1" {
		t.Errorf("virtual account creation calls = %v, want one for user-1", accounts.createCalls)
	}
	if !txBeginner.tx.committed {
		t.Error("tx not committed on a fully successful provisioning")
	}
	if created.UserID != "user-1" {
		t.Errorf("returned user ID = %q, want user-1", created.UserID)
	}
}

// TestUserService_ProvisionCustomer_AlreadyFullyProvisioned covers a
// redelivered user.registered event for a user_id that's already fully
// set up - this must be a quiet no-op, not an error, since NATS
// redelivery/publisher retries are a normal occurrence, not a duplicate
// signup attempt (unlike the old email-keyed Register, which treated a
// second call as a genuine duplicate).
func TestUserService_ProvisionCustomer_AlreadyFullyProvisioned(t *testing.T) {
	users := &fakeUserFinder{byID: map[string]*model.User{
		"user-1": {UserID: "user-1", Email: "exists@example.com"},
	}}
	userCreator := &fakeUserCreator{}
	walletCreator := &fakeWalletCreator{}
	accounts := &fakeVirtualAccountProvisioner{
		providerCount: 1,
		byUserID: map[string][]*model.VirtualAccount{
			"user-1": {{UserID: "user-1"}},
		},
	}
	svc := &UserService{
		users: users, userCreator: userCreator, walletCreator: walletCreator,
		virtualAccount: accounts, db: &fakeTxBeginner{},
	}

	result, _, err := svc.ProvisionCustomer(context.Background(), "user-1", "Existing", "Customer", "exists@example.com", "0800000000")
	if err != nil {
		t.Fatalf("ProvisionCustomer: %v", err)
	}
	if result.UserID != "user-1" {
		t.Errorf("returned user ID = %q, want user-1", result.UserID)
	}
	if len(userCreator.created) != 0 {
		t.Error("a new user row was created for a user_id that's already fully provisioned")
	}
	if len(accounts.createCalls) != 0 {
		t.Error("virtual account creation attempted for a user_id that already has one")
	}
}

// TestUserService_ProvisionCustomer_ResumesIncompleteProvisioning is the
// same resumability fix the old Register had: a prior attempt that got the
// user+wallet committed but failed on a provider call must be resumable.
func TestUserService_ProvisionCustomer_ResumesIncompleteProvisioning(t *testing.T) {
	users := &fakeUserFinder{byID: map[string]*model.User{
		"user-1": {UserID: "user-1", Email: "stuck@example.com"},
	}}
	userCreator := &fakeUserCreator{}
	walletCreator := &fakeWalletCreator{}
	accounts := &fakeVirtualAccountProvisioner{
		providerCount: 2, // no account yet for either provider
		byUserID:      map[string][]*model.VirtualAccount{},
	}
	svc := &UserService{
		users: users, userCreator: userCreator, walletCreator: walletCreator,
		virtualAccount: accounts, db: &fakeTxBeginner{},
	}

	result, _, err := svc.ProvisionCustomer(context.Background(), "user-1", "Stuck", "Customer", "stuck@example.com", "0800000000")
	if err != nil {
		t.Fatalf("ProvisionCustomer: %v", err)
	}
	if result.UserID != "user-1" {
		t.Errorf("returned user ID = %q, want the existing user-1, not a freshly created one", result.UserID)
	}
	if len(userCreator.created) != 0 {
		t.Error("a second user row was created on resume - want the existing one reused")
	}
	if len(walletCreator.calls) != 0 {
		t.Error("a second wallet was created on resume - want the existing one reused")
	}
	if len(accounts.createCalls) != 1 || accounts.createCalls[0] != "user-1" {
		t.Errorf("virtual account creation calls = %v, want exactly one retry for user-1", accounts.createCalls)
	}
}

// TestUserService_ProvisionCustomer_EmailCollisionIsAnomaly covers the
// case ProvisionCustomer's own doc comment flags: a unique-constraint hit
// on email during INSERT, for a user_id GetByID didn't already know about.
// Since authentication is the sole source of user_id and already enforces
// its own email uniqueness, this should never happen legitimately - it
// must surface as ErrEmailAlreadyExists (a data anomaly worth
// investigating), not be silently swallowed.
func TestUserService_ProvisionCustomer_EmailCollisionIsAnomaly(t *testing.T) {
	users := &fakeUserFinder{byID: map[string]*model.User{}}
	userCreator := &fakeUserCreator{err: &pgconn.PgError{Code: uniqueViolationCode}}
	walletCreator := &fakeWalletCreator{}
	accounts := &fakeVirtualAccountProvisioner{}
	svc := &UserService{
		users: users, userCreator: userCreator, walletCreator: walletCreator,
		virtualAccount: accounts, db: &fakeTxBeginner{},
	}

	_, _, err := svc.ProvisionCustomer(context.Background(), "user-2", "New", "Customer", "collision@example.com", "0800000000")
	if !errors.Is(err, ErrEmailAlreadyExists) {
		t.Fatalf("ProvisionCustomer() error = %v, want ErrEmailAlreadyExists", err)
	}
}

func TestUserService_ProvisionCustomer_VirtualAccountFailureLeavesUserAndWalletCommitted(t *testing.T) {
	users := &fakeUserFinder{byID: map[string]*model.User{}}
	userCreator := &fakeUserCreator{}
	walletCreator := &fakeWalletCreator{}
	accounts := &fakeVirtualAccountProvisioner{createErr: errors.New("monnify unavailable")}
	txBeginner := &fakeTxBeginner{}
	svc := &UserService{
		users: users, userCreator: userCreator, walletCreator: walletCreator,
		virtualAccount: accounts, db: txBeginner,
	}

	_, _, err := svc.ProvisionCustomer(context.Background(), "user-1", "New", "Customer", "new@example.com", "0800000000")
	if err == nil {
		t.Fatal("ProvisionCustomer() error = nil, want an error when the provider call fails")
	}

	if !txBeginner.tx.committed {
		t.Error("tx not committed - the user/wallet should already be durably created, only the provider step failed")
	}
	if len(userCreator.created) != 1 {
		t.Errorf("users created = %d, want 1 (committed before the provider call, not rolled back)", len(userCreator.created))
	}
}

func TestUserService_ProvisionCustomer_WalletCreationFailureRollsBackAndSkipsVirtualAccount(t *testing.T) {
	users := &fakeUserFinder{byID: map[string]*model.User{}}
	userCreator := &fakeUserCreator{}
	walletCreator := &fakeWalletCreator{err: errors.New("db error")}
	accounts := &fakeVirtualAccountProvisioner{}
	txBeginner := &fakeTxBeginner{}
	svc := &UserService{
		users: users, userCreator: userCreator, walletCreator: walletCreator,
		virtualAccount: accounts, db: txBeginner,
	}

	_, _, err := svc.ProvisionCustomer(context.Background(), "user-1", "New", "Customer", "new@example.com", "0800000000")
	if err == nil {
		t.Fatal("ProvisionCustomer() error = nil, want an error when wallet creation fails")
	}
	if txBeginner.tx.committed {
		t.Error("tx committed despite wallet creation failing - want a rollback")
	}
	if len(accounts.createCalls) != 0 {
		t.Error("virtual account creation attempted despite the tx never committing")
	}
}
