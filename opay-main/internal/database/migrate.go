package database

import (
	"context"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JpEbuka/opay/migrations"
)

func RunMigration(ctx context.Context, db *pgxpool.Pool) error {

	// Skip migration if disabled
	if os.Getenv("RUN_MIGRATION") == "false" {
		fmt.Println("[MIGRATION] Skipped")
		return nil
	}

	fmt.Println("[MIGRATION] Starting...")

	sql := migrations.Schema

	if len(sql) == 0 {
		return fmt.Errorf("schema.sql is empty")
	}

	fmt.Println("[MIGRATION] Executing schema.sql...")

	// Execute inside a transaction
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, sql)
	if err != nil {
		return fmt.Errorf("migration failed: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit migration: %w", err)
	}

	fmt.Println("[MIGRATION] Completed successfully")

	return nil
}
