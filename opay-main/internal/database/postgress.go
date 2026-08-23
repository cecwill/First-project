package database

import (
	"context"
	"log"

	"github.com/JpEbuka/opay/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Connect(cfg *config.Config) *pgxpool.Pool {

	log.Println("Creating pgx pool...")

	db, err := pgxpool.New(context.Background(), cfg.DBURL)
	if err != nil {
		log.Fatal(err)
	}

	if err := db.Ping(context.Background()); err != nil {
		log.Fatal(err)
	}

	log.Println("PostgreSQL connected successfully")

	if err := RunMigration(context.Background(), db); err != nil {
		log.Fatal(err)
	}

	return db
}
