package portal

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var initialSchema string

// Migrate applies the embedded PostgreSQL schema once per database.
func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Serialize concurrent invocations before creating the migration table.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7835462401)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS goodsentry_migrations (version integer PRIMARY KEY)"); err != nil {
			return err
		}
		if err := checkSchema(ctx, tx); !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err := tx.Exec(ctx, initialSchema); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO goodsentry_migrations (version) VALUES (1)")
		return err
	})
}

// CheckSchema reports whether the serve command can use the migrated schema.
func CheckSchema(ctx context.Context, db *pgxpool.Pool) error {
	return checkSchema(ctx, db)
}

func checkSchema(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) error {
	var version int
	return db.QueryRow(ctx, "SELECT version FROM goodsentry_migrations WHERE version = 1").Scan(&version)
}
