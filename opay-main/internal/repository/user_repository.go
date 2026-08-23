package repository

import (
	"context"

	"github.com/JpEbuka/opay/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UserRepository struct {
	db *pgxpool.Pool
}

func NewUserRepository(db *pgxpool.Pool) *UserRepository {
	return &UserRepository{
		db: db,
	}
}

// Create User. user.UserID must already be set by the caller - it's
// authentication's own user_id (see UserService.ProvisionCustomer's doc
// comment for why opay no longer mints its own), not DB-generated.
func (r *UserRepository) Create(
	ctx context.Context,
	user *model.User,
) (*model.User, error) {

	query := `
		INSERT INTO users (
			user_id,
			first_name,
			last_name,
			email,
			phone
		)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING
			status,
			created_at,
			updated_at
	`

	err := r.db.QueryRow(
		ctx,
		query,
		user.UserID,
		user.FirstName,
		user.LastName,
		user.Email,
		user.Phone,
	).Scan(
		&user.Status,
		&user.CreatedAt,
		&user.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return user, nil
}

// CreateTx is Create run against an already-open transaction, so
// UserService.ProvisionCustomer can commit the user row and its wallet
// atomically - see that method's own doc comment for why. Same query, same
// columns, just executed against tx instead of the pool directly.
func (r *UserRepository) CreateTx(
	ctx context.Context,
	tx pgx.Tx,
	user *model.User,
) (*model.User, error) {

	query := `
		INSERT INTO users (
			user_id,
			first_name,
			last_name,
			email,
			phone
		)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING
			status,
			created_at,
			updated_at
	`

	err := tx.QueryRow(
		ctx,
		query,
		user.UserID,
		user.FirstName,
		user.LastName,
		user.Email,
		user.Phone,
	).Scan(
		&user.Status,
		&user.CreatedAt,
		&user.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return user, nil
}

// Get User By ID
func (r *UserRepository) GetByID(
	ctx context.Context,
	userID string,
) (*model.User, error) {

	query := `
		SELECT
			user_id,
			first_name,
			last_name,
			email,
			phone,
			password_hash,
			status,
			created_at,
			updated_at
		FROM users
		WHERE user_id = $1
	`

	var user model.User

	err := r.db.QueryRow(ctx, query, userID).Scan(
		&user.UserID,
		&user.FirstName,
		&user.LastName,
		&user.Email,
		&user.Phone,
		&user.PasswordHash,
		&user.Status,
		&user.CreatedAt,
		&user.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return &user, nil
}

// Get User By Email
func (r *UserRepository) GetByEmail(
	ctx context.Context,
	email string,
) (*model.User, error) {

	query := `
		SELECT
			user_id,
			first_name,
			last_name,
			email,
			phone,
			password_hash,
			status,
			created_at,
			updated_at
		FROM users
		WHERE email = $1
	`

	var user model.User

	err := r.db.QueryRow(ctx, query, email).Scan(
		&user.UserID,
		&user.FirstName,
		&user.LastName,
		&user.Email,
		&user.Phone,
		&user.PasswordHash,
		&user.Status,
		&user.CreatedAt,
		&user.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return &user, nil
}
