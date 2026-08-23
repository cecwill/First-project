package repository

import (
	"context"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type CommissionLedgerRepository struct {
	db *pgxpool.Pool
}

func NewCommissionLedgerRepository(db *pgxpool.Pool) *CommissionLedgerRepository {
	return &CommissionLedgerRepository{db: db}
}

// CreateTx records entry within tx, so it commits atomically with the
// wallet credit and transaction row it explains (see
// EarningCreditService.Credit).
func (r *CommissionLedgerRepository) CreateTx(
	ctx context.Context,
	tx pgx.Tx,
	entry *model.CommissionLedgerEntry,
) error {

	// split_rule_id is nullable (no split_rules row matched - the default
	// applied) - NULL, not "", when empty.
	var splitRuleID any
	if entry.SplitRuleID != "" {
		splitRuleID = entry.SplitRuleID
	}

	query := `
		INSERT INTO commission_ledger (
			transaction_id,
			split_rule_id,
			gross_amount_cents,
			commission_amount_cents,
			net_amount_cents,
			owner_type,
			service_type
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING ledger_id, created_at
	`

	return tx.QueryRow(
		ctx,
		query,
		entry.TransactionID,
		splitRuleID,
		entry.GrossAmountCents,
		entry.CommissionAmountCents,
		entry.NetAmountCents,
		entry.OwnerType,
		entry.ServiceType,
	).Scan(&entry.LedgerID, &entry.CreatedAt)
}
