package migrations

import (
	"context"
	"crypto/rand"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestApplyWithPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the PostgreSQL migration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())

	schema := "migration_test_" + rand.Text()
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("remove test schema: %v", err)
		}
	}()

	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.RuntimeParams["search_path"] = identifier
	first, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close(context.Background())
	second, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close(context.Background())

	var group sync.WaitGroup
	for _, conn := range []*pgx.Conn{first, second} {
		group.Go(func() {
			if err := Apply(ctx, conn); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if t.Failed() {
		return
	}

	if _, err := first.Exec(ctx, "INSERT INTO foundation_media VALUES ('record', 'file.png')"); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, second); err != nil {
		t.Fatal(err)
	}
	var path string
	if err := second.QueryRow(ctx, "SELECT path FROM foundation_media WHERE id = 'record'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	if path != "file.png" {
		t.Fatalf("persisted path = %q, want file.png", path)
	}
	var applied int
	if err := second.QueryRow(ctx, "SELECT count(*) FROM torotoro_schema_migrations WHERE name = '0001_foundation.sql'").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("migration ledger entries = %d, want 1", applied)
	}
}
