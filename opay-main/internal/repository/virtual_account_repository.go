package repository

import (
	"context"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5/pgxpool"
)

type VirtualAccountRepository struct {
	db *pgxpool.Pool
}

func NewVirtualAccountRepository(db *pgxpool.Pool) *VirtualAccountRepository {
	return &VirtualAccountRepository{
		db: db,
	}
}

func (r *VirtualAccountRepository) Create(
	ctx context.Context,
	account *model.VirtualAccount,
) (*model.VirtualAccount, error) {

	query := `
		INSERT INTO virtual_accounts (
			user_id,
			account_number,
			bank_code,
			provider,
			provider_account_id,
			account_name,
			bank_name

		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING
			virtual_account_id,
			created_at,
			updated_at
	`

	err := r.db.QueryRow(
		ctx,
		query,
		account.UserID,
		account.AccountNumber,
		account.BankCode,
		account.Provider,
		account.ProviderAccountID,
		account.AccountName,
		account.BankName,
	).Scan(
		&account.VirtualAccountID,
		&account.CreatedAt,
		&account.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return account, nil
}

// GetByUserIDAndProvider looks up the one virtual account userID has with
// a specific provider (see the unique index on (user_id, provider) -
// every user now has one such account per registered payment provider,
// not a single account overall, so a lookup always needs both keys).
// Used by the deposit webhook/reconciliation paths: each provider's own
// adapter resolves a payment back to this platform's own accountReference
// (see provider.PaymentEvent), and this platform's own accountReference
// is always the depositor's UserID (see CreateVirtualAccount callers) -
// so looking up by (userID, provider) is exact, not a guess.
func (r *VirtualAccountRepository) GetByUserIDAndProvider(
	ctx context.Context,
	userID string,
	providerName string,
) (*model.VirtualAccount, error) {

	query := `
		SELECT
			virtual_account_id,
			user_id,
			account_name,
			account_number,
			bank_name,
			bank_code,
			provider,
			provider_account_id,
			created_at,
			updated_at
		FROM virtual_accounts
		WHERE user_id = $1 AND provider = $2
	`

	var account model.VirtualAccount

	err := r.db.QueryRow(ctx, query, userID, providerName).Scan(
		&account.VirtualAccountID,
		&account.UserID,
		&account.AccountName,
		&account.AccountNumber,
		&account.BankName,
		&account.BankCode,
		&account.Provider,
		&account.ProviderAccountID,
		&account.CreatedAt,
		&account.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return &account, nil
}

// ListByUserID returns every virtual account userID has - one per
// provider they've been provisioned with - so the depositor can be shown
// all their options (which bank account to transfer into) rather than
// just one.
func (r *VirtualAccountRepository) ListByUserID(
	ctx context.Context,
	userID string,
) ([]*model.VirtualAccount, error) {

	query := `
		SELECT
			virtual_account_id,
			user_id,
			account_name,
			account_number,
			bank_name,
			bank_code,
			provider,
			provider_account_id,
			created_at,
			updated_at
		FROM virtual_accounts
		WHERE user_id = $1
		ORDER BY provider
	`

	rows, err := r.db.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []*model.VirtualAccount
	for rows.Next() {
		var account model.VirtualAccount
		if err := rows.Scan(
			&account.VirtualAccountID,
			&account.UserID,
			&account.AccountName,
			&account.AccountNumber,
			&account.BankName,
			&account.BankCode,
			&account.Provider,
			&account.ProviderAccountID,
			&account.CreatedAt,
			&account.UpdatedAt,
		); err != nil {
			return nil, err
		}
		accounts = append(accounts, &account)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return accounts, nil
}
