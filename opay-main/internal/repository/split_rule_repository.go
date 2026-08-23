package repository

import (
	"context"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SplitRuleRepository struct {
	db *pgxpool.Pool
}

func NewSplitRuleRepository(db *pgxpool.Pool) *SplitRuleRepository {
	return &SplitRuleRepository{db: db}
}

// FindActiveRule returns the active split rule for serviceType, preferring
// one scoped to ownerID over the service-wide default (owner_id IS NULL) -
// pgx.ErrNoRows means no rule exists yet at all, which SplitService treats
// as "use the zero-commission default" (see split_rules' own doc comment
// in migrations/schema.sql), not an error.
func (r *SplitRuleRepository) FindActiveRule(
	ctx context.Context,
	serviceType, ownerID string,
) (*model.SplitRule, error) {

	// NULL, not "" - an empty-string owner_id would never match a real
	// UUID column and would also fail the "OR owner_id IS NULL" branch's
	// intent of finding the service-wide default when the caller has no
	// owner-specific ID to look up.
	var ownerIDParam any
	if ownerID != "" {
		ownerIDParam = ownerID
	}

	query := `
		SELECT split_rule_id, platform_commission_bp
		FROM split_rules
		WHERE service_type = $1
			AND active = true
			AND (owner_id = $2 OR owner_id IS NULL)
			AND effective_from <= now()
			AND (effective_to IS NULL OR effective_to > now())
		ORDER BY owner_id NULLS LAST
		LIMIT 1
	`

	var rule model.SplitRule
	err := r.db.QueryRow(ctx, query, serviceType, ownerIDParam).Scan(
		&rule.SplitRuleID,
		&rule.PlatformCommissionBP,
	)
	if err != nil {
		return nil, err
	}

	return &rule, nil
}

// Create inserts a new split rule - split_rules is append-only by design
// (see migrations/schema.sql's own doc comment): changing a commission
// means deactivating the old rule (see Deactivate) and creating a new one,
// never updating a row in place, so history stays reconstructable.
func (r *SplitRuleRepository) Create(
	ctx context.Context,
	rule *model.SplitRule,
) (*model.SplitRule, error) {

	var ownerIDParam any
	if rule.OwnerID != "" {
		ownerIDParam = rule.OwnerID
	}

	var createdByParam any
	if rule.CreatedBy != "" {
		createdByParam = rule.CreatedBy
	}

	query := `
		INSERT INTO split_rules (
			service_type,
			owner_id,
			platform_commission_bp,
			created_by
		)
		VALUES ($1, $2, $3, $4)
		RETURNING split_rule_id, effective_from, active, created_at
	`

	err := r.db.QueryRow(
		ctx, query, rule.ServiceType, ownerIDParam, rule.PlatformCommissionBP, createdByParam,
	).Scan(&rule.SplitRuleID, &rule.EffectiveFrom, &rule.Active, &rule.CreatedAt)
	if err != nil {
		return nil, err
	}

	return rule, nil
}

// List lists split rules, newest first, optionally filtered by
// serviceType (empty = every service_type). Includes inactive/expired
// rules, unlike FindActiveRule - this is for admin visibility into the
// full history, not for the live split-application path.
func (r *SplitRuleRepository) List(
	ctx context.Context,
	serviceType string,
	limit, offset int,
) ([]*model.SplitRule, error) {

	var serviceTypeParam any
	if serviceType != "" {
		serviceTypeParam = serviceType
	}

	query := `
		SELECT
			split_rule_id,
			service_type,
			COALESCE(owner_id::text, ''),
			platform_commission_bp,
			effective_from,
			effective_to,
			active,
			COALESCE(created_by, ''),
			created_at
		FROM split_rules
		WHERE ($1::text IS NULL OR service_type = $1)
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.db.Query(ctx, query, serviceTypeParam, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rules []*model.SplitRule
	for rows.Next() {
		var rule model.SplitRule
		if err := rows.Scan(
			&rule.SplitRuleID,
			&rule.ServiceType,
			&rule.OwnerID,
			&rule.PlatformCommissionBP,
			&rule.EffectiveFrom,
			&rule.EffectiveTo,
			&rule.Active,
			&rule.CreatedBy,
			&rule.CreatedAt,
		); err != nil {
			return nil, err
		}
		rules = append(rules, &rule)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return rules, nil
}

// Deactivate flips a rule's active flag off - the "change a commission"
// half of the append-only pattern Create's own doc comment describes.
// Returns pgx.ErrNoRows (via RowsAffected) if splitRuleID doesn't exist.
func (r *SplitRuleRepository) Deactivate(ctx context.Context, splitRuleID string) error {
	tag, err := r.db.Exec(ctx, `UPDATE split_rules SET active = false WHERE split_rule_id = $1`, splitRuleID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
