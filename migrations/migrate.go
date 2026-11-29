// Package migrations applies the SQL migrations bundled with a release.
package migrations

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
)

//go:embed *.sql
var files embed.FS

// The transaction-level lock is common to all ToroToro migrators for this database.
const lockID int64 = 0x544f524f544f524f

// Apply records each migration's digest in the same transaction as its SQL.
func Apply(ctx context.Context, conn *pgx.Conn) error {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return err
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migrations: %w", err)
	}
	defer tx.Rollback(ctx)

	// Acquire the lock before any table access so concurrent first runs are safe.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", lockID); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS torotoro_schema_migrations (
			name text PRIMARY KEY,
			checksum text NOT NULL,
			applied_at timestamptz NOT NULL DEFAULT now()
		)
	`); err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}

	for _, name := range names {
		if err := applyFile(ctx, tx, name); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}
	return nil
}

func applyFile(ctx context.Context, tx pgx.Tx, name string) error {
	sql, err := files.ReadFile(name)
	if err != nil {
		return err
	}
	checksum := fmt.Sprintf("%x", sha256.Sum256(sql))
	var previous string
	err = tx.QueryRow(ctx, "SELECT checksum FROM torotoro_schema_migrations WHERE name = $1", name).Scan(&previous)
	switch {
	case err == nil:
		if checksum != previous {
			return errors.New("applied migration has been modified")
		}
		return nil
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}

	if _, err := tx.Exec(ctx, string(sql)); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO torotoro_schema_migrations (name, checksum) VALUES ($1, $2)", name, checksum)
	return err
}
