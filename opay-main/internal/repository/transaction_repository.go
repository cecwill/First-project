package repository

import (
	"context"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type TransactionRepository struct {
	db *pgxpool.Pool
}

func NewTransactionRepository(db *pgxpool.Pool) *TransactionRepository {
	return &TransactionRepository{db: db}
}

func (r *TransactionRepository) Create(
	ctx context.Context,
	tx pgx.Tx,
	transaction *model.Transaction,
) error {
	query := `INSERT INTO transactions (
    wallet_id,
    amount,
    type,
    reference,
    balance_before,
    balance_after,
    provider_account_id,
    payment_provider,
    status,
    service_type,
    service_reference,
    metadata
)
VALUES (
    $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12
)
RETURNING
    transaction_id,
    created_at,
    updated_at
	`

	err := tx.QueryRow(
		ctx,
		query,
		transaction.WalletID,
		transaction.Amount,
		transaction.Type,
		transaction.Reference,
		transaction.BalanceBefore,
		transaction.BalanceAfter,
		transaction.ProviderAccountID,
		transaction.PaymentProvider,
		transaction.Status,
		transaction.ServiceType,
		transaction.ServiceReference,
		transaction.Metadata,
	).Scan(
		&transaction.TransactionID,
		&transaction.CreatedAt,
		&transaction.UpdatedAt,
	)

	if err != nil {
		return err
	}

	return nil
}

func (r *TransactionRepository) GetByReference(
	ctx context.Context,
	reference string,
) (*model.Transaction, error) {
	query := `
		SELECT
			transaction_id,
			wallet_id,
			amount,
			type,
			reference,
			balance_before,
			balance_after,
			provider_account_id,
			payment_provider,
			status,
			service_type,
			service_reference,
			metadata,
			created_at,
			updated_at
		FROM transactions
		WHERE reference = $1
	`

	var transaction model.Transaction

	err := r.db.QueryRow(ctx, query, reference).Scan(
		&transaction.TransactionID,
		&transaction.WalletID,
		&transaction.Amount,
		&transaction.Type,
		&transaction.Reference,
		&transaction.BalanceBefore,
		&transaction.BalanceAfter,
		&transaction.ProviderAccountID,
		&transaction.PaymentProvider,
		&transaction.Status,
		&transaction.ServiceType,
		&transaction.ServiceReference,
		&transaction.Metadata,
		&transaction.CreatedAt,
		&transaction.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return &transaction, nil
}

// ListByServiceType lists transactions, newest first, optionally filtered
// to a single service_type - empty string means every service_type. Same
// admin-service/Phase-2-permission-gating note as
// WalletRepository.ListByOwnerType.
func (r *TransactionRepository) ListByServiceType(
	ctx context.Context,
	serviceType string,
	limit, offset int,
) ([]*model.Transaction, error) {

	var serviceTypeParam any
	if serviceType != "" {
		serviceTypeParam = serviceType
	}

	query := `
		SELECT
			transaction_id,
			wallet_id,
			amount,
			type,
			reference,
			balance_before,
			balance_after,
			provider_account_id,
			payment_provider,
			status,
			service_type,
			service_reference,
			metadata,
			created_at,
			updated_at
		FROM transactions
		WHERE ($1::text IS NULL OR service_type = $1)
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.db.Query(ctx, query, serviceTypeParam, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var transactions []*model.Transaction
	for rows.Next() {
		var txn model.Transaction
		if err := rows.Scan(
			&txn.TransactionID,
			&txn.WalletID,
			&txn.Amount,
			&txn.Type,
			&txn.Reference,
			&txn.BalanceBefore,
			&txn.BalanceAfter,
			&txn.ProviderAccountID,
			&txn.PaymentProvider,
			&txn.Status,
			&txn.ServiceType,
			&txn.ServiceReference,
			&txn.Metadata,
			&txn.CreatedAt,
			&txn.UpdatedAt,
		); err != nil {
			return nil, err
		}
		transactions = append(transactions, &txn)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return transactions, nil
}
