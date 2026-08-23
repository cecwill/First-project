package repository

import (
	"context"
	"errors"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrInsufficientBalance means the wallet exists but doesn't have enough
// balance to cover the debit - a legitimate outcome (publish
// payment.failed), not a database error.
var ErrInsufficientBalance = errors.New("insufficient balance")

type WalletRepository struct {
	db *pgxpool.Pool
}

func NewWalletRepository(db *pgxpool.Pool) *WalletRepository {
	return &WalletRepository{db: db}
}

func (r *WalletRepository) DB() *pgxpool.Pool {
	return r.db
}

// CreateWallet always creates a CUSTOMER wallet - every caller of this
// method predates owner_type and expects exactly that (WalletService,
// behind the POST /wallet endpoint). DRIVER/RESTAURANT/PLATFORM wallets
// are only ever created via GetOrCreateWalletTx below, JIT on first
// earning - opay has no signup event for "this person is now a driver",
// unlike CUSTOMER wallets which are provisioned off authentication's
// user.registered.
func (r *WalletRepository) CreateWallet(
	ctx context.Context,
	userID string,
) (*model.Wallet, error) {

	wallet := &model.Wallet{
		UserID:    userID,
		OwnerType: model.OwnerTypeCustomer,
		Balance:   0,
		Currency:  "NGN",
		Status:    "ACTIVE",
	}

	query := `
		INSERT INTO wallets (
			user_id,
			owner_type,
			balance,
			currency,
			status
		)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING
			wallet_id,
			created_at,
			updated_at
	`

	err := r.db.QueryRow(
		ctx,
		query,
		wallet.UserID,
		wallet.OwnerType,
		wallet.Balance,
		wallet.Currency,
		wallet.Status,
	).Scan(
		&wallet.WalletID,
		&wallet.CreatedAt,
		&wallet.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return wallet, nil
}

// CreateWalletTx is CreateWallet run against an already-open transaction,
// so UserService.ProvisionCustomer can commit the user row and its wallet
// atomically - see that method's own doc comment for why. Same query, just
// executed against tx instead of the pool directly; the standalone
// CreateWallet above stays as-is for its other caller (WalletService,
// behind the POST /wallet endpoint), which has no user-creation
// transaction to join. Always CUSTOMER - see CreateWallet's own comment.
func (r *WalletRepository) CreateWalletTx(
	ctx context.Context,
	tx pgx.Tx,
	userID string,
) (*model.Wallet, error) {

	wallet := &model.Wallet{
		UserID:    userID,
		OwnerType: model.OwnerTypeCustomer,
		Balance:   0,
		Currency:  "NGN",
		Status:    "ACTIVE",
	}

	query := `
		INSERT INTO wallets (
			user_id,
			owner_type,
			balance,
			currency,
			status
		)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING
			wallet_id,
			created_at,
			updated_at
	`

	err := tx.QueryRow(
		ctx,
		query,
		wallet.UserID,
		wallet.OwnerType,
		wallet.Balance,
		wallet.Currency,
		wallet.Status,
	).Scan(
		&wallet.WalletID,
		&wallet.CreatedAt,
		&wallet.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return wallet, nil
}

// GetOrCreateWalletTx finds ownerType's wallet for userID, creating it
// (balance 0) within tx if this is the first time - the earnings-crediting
// path's equivalent of ProvisionCustomer's JIT wallet creation, needed
// because opay has no "this person is now a driver/restaurant" signup
// event to provision ahead of time (see this method's callers:
// EarningCreditService).
func (r *WalletRepository) GetOrCreateWalletTx(
	ctx context.Context,
	tx pgx.Tx,
	userID, ownerType string,
) (*model.Wallet, error) {

	wallet, err := r.getByUserIDAndTypeTx(ctx, tx, userID, ownerType)
	if err == nil {
		return wallet, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	wallet = &model.Wallet{
		UserID:    userID,
		OwnerType: ownerType,
		Balance:   0,
		Currency:  "NGN",
		Status:    "ACTIVE",
	}

	query := `
		INSERT INTO wallets (
			user_id,
			owner_type,
			balance,
			currency,
			status
		)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING
			wallet_id,
			created_at,
			updated_at
	`

	err = tx.QueryRow(
		ctx,
		query,
		wallet.UserID,
		wallet.OwnerType,
		wallet.Balance,
		wallet.Currency,
		wallet.Status,
	).Scan(
		&wallet.WalletID,
		&wallet.CreatedAt,
		&wallet.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return wallet, nil
}

func (r *WalletRepository) getByUserIDAndTypeTx(
	ctx context.Context,
	tx pgx.Tx,
	userID, ownerType string,
) (*model.Wallet, error) {

	query := `
		SELECT
			wallet_id,
			user_id,
			owner_type,
			balance,
			currency,
			status,
			created_at,
			updated_at
		FROM wallets
		WHERE user_id = $1 AND owner_type = $2
	`

	var wallet model.Wallet

	err := tx.QueryRow(ctx, query, userID, ownerType).Scan(
		&wallet.WalletID,
		&wallet.UserID,
		&wallet.OwnerType,
		&wallet.Balance,
		&wallet.Currency,
		&wallet.Status,
		&wallet.CreatedAt,
		&wallet.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return &wallet, nil
}

// GetByUserID always looks up the CUSTOMER wallet - every caller of this
// method predates owner_type (WalletService's HTTP handlers, chowdeck's
// CapturePayment path, uber's fare debit) and expects exactly that.
func (r *WalletRepository) GetByUserID(
	ctx context.Context,
	userID string,
) (*model.Wallet, error) {

	query := `
		SELECT
			wallet_id,
			user_id,
			owner_type,
			balance,
			currency,
			status,
			created_at,
			updated_at
		FROM wallets
		WHERE user_id = $1 AND owner_type = $2
	`

	var wallet model.Wallet

	err := r.db.QueryRow(ctx, query, userID, model.OwnerTypeCustomer).Scan(
		&wallet.WalletID,
		&wallet.UserID,
		&wallet.OwnerType,
		&wallet.Balance,
		&wallet.Currency,
		&wallet.Status,
		&wallet.CreatedAt,
		&wallet.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return &wallet, nil
}

// Debit atomically deducts amount (in Balance's existing unit) from a
// wallet within tx, returning the balance before and after so the caller
// can record a Transaction with both. The WHERE clause makes the
// sufficient-balance check atomic against concurrent debits on the same
// wallet, rather than a separate read-then-write race. Returns
// ErrInsufficientBalance (not a database error - a legitimate outcome the
// caller should turn into a payment.failed, not retry) if the wallet's
// balance is too low. Assumes the caller already confirmed the wallet
// exists (e.g. via GetByUserID) before calling this - a NoRows result here
// is treated as insufficient balance, not "wallet not found".
func (r *WalletRepository) Debit(
	ctx context.Context,
	tx pgx.Tx,
	walletID string,
	amount float64,
) (balanceBefore, balanceAfter float64, err error) {
	query := `
		UPDATE wallets
		SET balance = balance - $1, updated_at = now()
		WHERE wallet_id = $2 AND balance >= $1
		RETURNING balance + $1, balance
	`

	err = tx.QueryRow(ctx, query, amount, walletID).Scan(&balanceBefore, &balanceAfter)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, 0, ErrInsufficientBalance
		}
		return 0, 0, err
	}
	return balanceBefore, balanceAfter, nil
}

// Credit atomically adds amount (in Balance's existing unit) to a wallet
// within tx, returning the balance before and after so the caller can
// record a Transaction with both - same shape as Debit, minus the
// sufficient-balance guard (a credit can never make the balance invalid).
// Assumes the caller already confirmed the wallet exists before calling
// this - a NoRows result here means walletID doesn't exist.
func (r *WalletRepository) Credit(
	ctx context.Context,
	tx pgx.Tx,
	walletID string,
	amount float64,
) (balanceBefore, balanceAfter float64, err error) {
	query := `
		UPDATE wallets
		SET balance = balance + $1, updated_at = now()
		WHERE wallet_id = $2
		RETURNING balance - $1, balance
	`

	err = tx.QueryRow(ctx, query, amount, walletID).Scan(&balanceBefore, &balanceAfter)
	if err != nil {
		return 0, 0, err
	}
	return balanceBefore, balanceAfter, nil
}

func (r *WalletRepository) GetByWalletID(
	ctx context.Context,
	walletID string,
) (*model.Wallet, error) {

	query := `
	SELECT
			wallet_id,
			user_id,
			owner_type,
			balance,
			currency,
			status,
			created_at,
			updated_at
		FROM wallets
		WHERE wallet_id = $1
	`

	var wallet model.Wallet

	err := r.db.QueryRow(ctx, query, walletID).Scan(
		&wallet.WalletID,
		&wallet.UserID,
		&wallet.OwnerType,
		&wallet.Balance,
		&wallet.Currency,
		&wallet.Status,
		&wallet.CreatedAt,
		&wallet.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return &wallet, nil
}

// ListByOwnerType lists wallets, newest first, optionally filtered to a
// single owner_type - empty string means every owner_type. For
// admin-service's use (see internal/handler/admin_handler.go); not
// permission-gated here yet (see this platform's wallet/dashboard plan,
// Phase 2: authentication's RBAC + admin-service is what's meant to sit in
// front of this).
func (r *WalletRepository) ListByOwnerType(
	ctx context.Context,
	ownerType string,
	limit, offset int,
) ([]*model.Wallet, error) {

	var ownerTypeParam any
	if ownerType != "" {
		ownerTypeParam = ownerType
	}

	query := `
		SELECT
			wallet_id,
			user_id,
			owner_type,
			balance,
			currency,
			status,
			created_at,
			updated_at
		FROM wallets
		WHERE ($1::text IS NULL OR owner_type = $1)
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.db.Query(ctx, query, ownerTypeParam, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var wallets []*model.Wallet
	for rows.Next() {
		var wallet model.Wallet
		if err := rows.Scan(
			&wallet.WalletID,
			&wallet.UserID,
			&wallet.OwnerType,
			&wallet.Balance,
			&wallet.Currency,
			&wallet.Status,
			&wallet.CreatedAt,
			&wallet.UpdatedAt,
		); err != nil {
			return nil, err
		}
		wallets = append(wallets, &wallet)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return wallets, nil
}
