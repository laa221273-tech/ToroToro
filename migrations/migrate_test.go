package migrations

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

	t.Run("pilot menu cleanup", func(t *testing.T) {
		checkPilotCleanup(t, ctx, first)
	})
	t.Run("catalog constraints", func(t *testing.T) {
		checkCatalogConstraints(t, ctx, first)
	})
	t.Run("guest order constraints", func(t *testing.T) {
		checkGuestOrderConstraints(t, ctx, first)
	})
}

func checkCatalogConstraints(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	var categoryID, itemID string
	if err := conn.QueryRow(ctx, "INSERT INTO menu_categories (name) VALUES ('Тестовое меню') RETURNING id::text").Scan(&categoryID); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `
		INSERT INTO menu_items (category_id, name, price_kopecks)
		VALUES ($1, 'Тестовое блюдо', 12345) RETURNING id::text
	`, categoryID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `
		INSERT INTO menu_photos (item_id, original_path, thumbnail_path, content_type)
		VALUES ($1, 'original/test.jpg', 'thumb/test.jpg', 'image/jpeg')
	`, itemID); err != nil {
		t.Fatal(err)
	}

	const missingID = "00000000-0000-0000-0000-000000000000"
	for _, test := range []struct {
		name string
		sql  string
		arg  string
		code string
	}{
		{"negative price", "UPDATE menu_items SET price_kopecks = -1 WHERE id = $1", itemID, "23514"},
		{"missing category", "UPDATE menu_items SET category_id = $1", missingID, "23503"},
		{"category with a dish", "DELETE FROM menu_categories WHERE id = $1", categoryID, "23503"},
		{"missing dish", "UPDATE menu_photos SET item_id = $1", missingID, "23503"},
		{"missing session owner", `
			INSERT INTO admin_sessions (token_hash, admin_id, csrf_token, expires_at)
			VALUES (decode(repeat('00', 32), 'hex'), $1, 'csrf-token', now() + interval '1 hour')
		`, missingID, "23503"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := conn.Exec(ctx, test.sql, test.arg)
			var dbErr *pgconn.PgError
			if !errors.As(err, &dbErr) || dbErr.Code != test.code {
				t.Fatalf("want SQLSTATE %s, got %v", test.code, err)
			}
		})
	}
}

func checkGuestOrderConstraints(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	var number int64
	if err := conn.QueryRow(ctx, `
		INSERT INTO guest_orders (status_token_hash, fulfillment, customer_name, phone,
			payment_method, subtotal_kopecks, delivery_kopecks, total_kopecks)
		VALUES (decode(repeat('00', 32), 'hex'), 'pickup', 'Гость', '+79990000001', 'cash', 24000, 0, 24000)
		RETURNING number
	`).Scan(&number); err != nil {
		t.Fatal(err)
	}

	var dishID string
	if err := conn.QueryRow(ctx, `
		WITH category AS (
			INSERT INTO menu_categories (name) VALUES ('Тест снимка') RETURNING id
		)
		INSERT INTO menu_items (category_id, name, price_kopecks)
		SELECT id, 'Ролл', 12000 FROM category RETURNING id::text
	`).Scan(&dishID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `
		INSERT INTO guest_order_items (order_number, position, dish_id, name, composition, quantity, unit_price_kopecks)
		VALUES ($1, 0, $2, 'Ролл', 'Рис и рыба', 2, 12000)
	`, number, dishID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "DELETE FROM menu_items WHERE id = $1", dishID); err != nil {
		t.Fatal(err)
	}
	var name, composition string
	var quantity int
	var unitPrice int64
	if err := conn.QueryRow(ctx, `
		SELECT name, composition, quantity, unit_price_kopecks FROM guest_order_items
		WHERE order_number = $1 AND dish_id = $2
	`, number, dishID).Scan(&name, &composition, &quantity, &unitPrice); err != nil {
		t.Fatal(err)
	}
	if name != "Ролл" || composition != "Рис и рыба" || quantity != 2 || unitPrice != 12000 {
		t.Fatalf("order item snapshot changed: %q, %q, %d, %d", name, composition, quantity, unitPrice)
	}

	if _, err := conn.Exec(ctx, `
		INSERT INTO guest_order_attempts (key_hash, request_hash, order_number)
		VALUES (decode(repeat('01', 32), 'hex'), decode(repeat('02', 32), 'hex'), $1)
	`, number); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "INSERT INTO guest_order_history (order_number, to_status) VALUES ($1, 'new')", number); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name string
		sql  string
		code string
	}{
		{"delivery requires address", "UPDATE guest_orders SET fulfillment = 'delivery' WHERE number = $1", "23514"},
		{"total matches charges", "UPDATE guest_orders SET total_kopecks = 1 WHERE number = $1", "23514"},
		{"pickup has no delivery charge", "UPDATE guest_orders SET delivery_kopecks = 1, total_kopecks = 24001 WHERE number = $1", "23514"},
		{"payment requires time", "UPDATE guest_orders SET status = 'paid' WHERE number = $1", "23514"},
		{"decline requires reason", "UPDATE guest_orders SET status = 'declined' WHERE number = $1", "23514"},
		{"items have a positive quantity", "UPDATE guest_order_items SET quantity = 0 WHERE order_number = $1", "23514"},
		{"one attempt per order", `
			INSERT INTO guest_order_attempts (key_hash, request_hash, order_number)
			VALUES (decode(repeat('03', 32), 'hex'), decode(repeat('04', 32), 'hex'), $1)
		`, "23505"},
		{"cannot skip acceptance", `
			INSERT INTO guest_order_history (order_number, from_status, to_status) VALUES ($1, 'new', 'paid')
		`, "23514"},
		{"unique creation history", "INSERT INTO guest_order_history (order_number, to_status) VALUES ($1, 'new')", "23505"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := conn.Exec(ctx, test.sql, number)
			var dbErr *pgconn.PgError
			if !errors.As(err, &dbErr) || dbErr.Code != test.code {
				t.Fatalf("want SQLSTATE %s, got %v", test.code, err)
			}
		})
	}
}
