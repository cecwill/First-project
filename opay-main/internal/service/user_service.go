package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/JpEbuka/opay/internal/events"
	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrEmailAlreadyExists means a user with this email has already
// completed provisioning (user row, wallet, and a virtual account with
// every registered payment provider all exist) under a *different*
// user_id - since authentication is the sole source of user_id and
// enforces its own email uniqueness, this should never legitimately
// happen; treat it as a data anomaly worth investigating, not a normal
// idempotent-replay case (see ProvisionCustomer's own doc comment for
// that distinction, handled separately via GetByID).
var ErrEmailAlreadyExists = errors.New("email already exists")

// Narrow interfaces for what UserService actually needs from each
// collaborator - same reasoning as trip_settlement_service.go's own set.
// *repository.UserRepository/*repository.WalletRepository/
// *VirtualAccountService all already satisfy these structurally.

type userFinder interface {
	GetByID(ctx context.Context, userID string) (*model.User, error)
}

type userCreator interface {
	CreateTx(ctx context.Context, tx pgx.Tx, user *model.User) (*model.User, error)
}

type walletCreator interface {
	CreateWalletTx(ctx context.Context, tx pgx.Tx, userID string) (*model.Wallet, error)
}

// virtualAccountProvisioner is what UserService needs from
// VirtualAccountService: create-or-resume every provider's account, and
// list what already exists (to tell a genuine duplicate email from a
// resumable partial registration - see Register's own doc comment).
type virtualAccountProvisioner interface {
	CreateVirtualAccounts(ctx context.Context, userID, accountReference, accountName, customerEmail, customerName string) ([]*model.VirtualAccount, error)
	ListByUserID(ctx context.Context, userID string) ([]*model.VirtualAccount, error)
	ProviderCount() int
}

type UserService struct {
	users          userFinder
	userCreator    userCreator
	walletCreator  walletCreator
	virtualAccount virtualAccountProvisioner
	db             txBeginner
}

func NewUserService(
	userRepo *repository.UserRepository,
	walletRepo *repository.WalletRepository,
	virtualAccountService *VirtualAccountService,
	db txBeginner,
) *UserService {
	return &UserService{
		users:          userRepo,
		userCreator:    userRepo,
		walletCreator:  walletRepo,
		virtualAccount: virtualAccountService,
		db:             db,
	}
}

// Handle decodes a user.registered payload (published by authentication
// right after a signup commits) and provisions that user's opay side.
// Returned errors are infrastructure-only - see ProvisionCustomer.
func (s *UserService) Handle(ctx context.Context, payload []byte) error {
	var evt events.UserRegisteredEvent
	if err := json.Unmarshal(payload, &evt); err != nil {
		return fmt.Errorf("user provisioning: decode payload: %w", err)
	}
	if evt.UserID == "" {
		return fmt.Errorf("user provisioning: user.registered event missing user_id")
	}

	_, _, err := s.ProvisionCustomer(ctx, evt.UserID, evt.FirstName, evt.LastName, evt.Email, evt.Phone)
	return err
}

// ProvisionCustomer creates opay's shadow user row, a CUSTOMER wallet, and
// a virtual deposit account with every registered payment provider (see
// VirtualAccountService), keyed by authentication's own user_id -
// authentication is the sole source of identity from here on; opay never
// mints a user_id of its own (see this platform's Phase 0 identity-
// reconciliation note: opay previously ran an independent /auth/register
// that nothing in super-frontend actually called).
//
// The user+wallet are committed atomically in one DB transaction; provider
// account creation is real outbound HTTP calls and can't be part of that
// transaction (an external side effect can't be rolled back), so it runs
// after commit - and each provider is independent, so one failing doesn't
// block the others (see VirtualAccountService.CreateVirtualAccounts).
//
// Idempotent by user_id, not email: authentication's own event may be
// redelivered (a retried publish, a second replica), and this must be a
// safe no-op/resume in that case, not a duplicate-user error.
func (s *UserService) ProvisionCustomer(
	ctx context.Context,
	userID, firstName, lastName, email, phone string,
) (*model.User, []*model.VirtualAccount, error) {

	existingUser, err := s.users.GetByID(ctx, userID)
	if err == nil && existingUser != nil {
		existingAccounts, err := s.virtualAccount.ListByUserID(ctx, existingUser.UserID)
		if err != nil {
			return nil, nil, fmt.Errorf("provision customer: check existing virtual accounts: %w", err)
		}
		if len(existingAccounts) >= s.virtualAccount.ProviderCount() {
			return existingUser, existingAccounts, nil
		}

		accounts, err := s.createVirtualAccounts(ctx, existingUser)
		if err != nil {
			return nil, nil, fmt.Errorf("provision customer: resume virtual account creation: %w", err)
		}
		return existingUser, accounts, nil
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, fmt.Errorf("provision customer: check existing user: %w", err)
	}

	user := &model.User{
		UserID:    userID,
		FirstName: firstName,
		LastName:  lastName,
		Email:     email,
		Phone:     phone,
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("provision customer: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	createdUser, err := s.userCreator.CreateTx(ctx, tx, user)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, nil, fmt.Errorf("%w: %s", ErrEmailAlreadyExists, email)
		}
		return nil, nil, fmt.Errorf("provision customer: create user: %w", err)
	}

	if _, err := s.walletCreator.CreateWalletTx(ctx, tx, createdUser.UserID); err != nil {
		return nil, nil, fmt.Errorf("provision customer: create wallet: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("provision customer: commit: %w", err)
	}

	accounts, err := s.createVirtualAccounts(ctx, createdUser)
	if err != nil {
		return nil, nil, fmt.Errorf("provision customer: create virtual accounts: %w", err)
	}

	return createdUser, accounts, nil
}

// isUniqueViolation recognizes Postgres' SQLSTATE 23505 - see
// webhook_service.go's uniqueViolationCode doc comment for the identical
// reasoning; here it distinguishes a genuine email collision (a data
// anomaly - authentication should never issue two user_ids for the same
// email) from ProvisionCustomer's normal by-user_id idempotency path,
// which is handled separately above via GetByID and never reaches this
// INSERT at all on a replay.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode
}

func (s *UserService) createVirtualAccounts(ctx context.Context, user *model.User) ([]*model.VirtualAccount, error) {
	return s.virtualAccount.CreateVirtualAccounts(
		ctx,
		user.UserID,
		user.UserID, // account reference (UUID is unique).
		user.FirstName+" "+user.LastName,
		user.Email,
		user.FirstName+" "+user.LastName,
	)
}
