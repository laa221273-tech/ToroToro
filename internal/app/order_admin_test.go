package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"torotoro/internal/adminauth"
	"torotoro/internal/config"
)

func TestOrderPaymentAndArchiveWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := openCatalogTestDatabase(t, ctx)
	const password = "staging order test password"
	hash, err := adminauth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO admin_accounts (username, password_hash) VALUES ('owner', $1)", hash); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(NewHandler(config.Config{}, pool))
	t.Cleanup(server.Close)
	guest := catalogTestClient{t: t, baseURL: server.URL, client: server.Client()}
	const adminRoot = "/api/v1/admin/orders"
	guest.json(http.MethodGet, adminRoot, nil, http.StatusUnauthorized)
	admin, _ := signInForCatalogTest(t, guest, password)
	var keyID uint64
	insert := func(fulfillment, status string, delivery int64, paidAt *time.Time) int64 {
		t.Helper()
		address := any(nil)
		if fulfillment == "delivery" {
			address = "Тестовая улица, 1"
		}
		keyID++
		key := make([]byte, 32)
		binary.BigEndian.PutUint64(key, keyID)
		var number int64
		if err := pool.QueryRow(ctx, `INSERT INTO guest_orders
			(status, status_token_hash, fulfillment, customer_name, phone, address, payment_method,
			 subtotal_kopecks, delivery_kopecks, total_kopecks, created_at, paid_at)
			VALUES ($1, $2, $3, 'Тестовый заказ', '+79990000001', $4, 'cash', 100000, $5, 100000 + $5::bigint,
			        '2026-03-16 00:00:00+00', $6) RETURNING number`, status, key, fulfillment, address, delivery, paidAt).Scan(&number); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO guest_order_items (order_number, position, dish_id,
			name, composition, quantity, unit_price_kopecks)
			VALUES ($1, 1, gen_random_uuid(), 'Тестовое блюдо', 'Рис', 2, 50000)`, number); err != nil {
			t.Fatal(err)
		}
		return number
	}
	number := insert("pickup", "new", 0, nil)
	decisionURL := fmt.Sprintf("%s/%d/decision", adminRoot, number)
	paymentURL := fmt.Sprintf("%s/%d/payment", adminRoot, number)
	withoutCSRF := admin
	withoutCSRF.csrf = ""
	withoutCSRF.json(http.MethodPost, decisionURL, map[string]string{"decision": "accept"}, http.StatusForbidden)
	admin.json(http.MethodPost, paymentURL, nil, http.StatusConflict)
	admin.json(http.MethodPost, decisionURL, map[string]string{"decision": "accept"}, http.StatusOK)
	admin.json(http.MethodPost, decisionURL, map[string]string{"decision": "decline", "reason": "Нет блюда"}, http.StatusConflict)

	type paymentResult struct {
		response adminOrder
		err      error
	}
	results := make(chan paymentResult, 2)
	for range 2 {
		go func() {
			request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+paymentURL, nil)
			if err != nil {
				results <- paymentResult{err: err}
				return
			}
			request.Header.Set("X-CSRF-Token", admin.csrf)
			response, err := admin.client.Do(request)
			if err != nil {
				results <- paymentResult{err: err}
				return
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK {
				results <- paymentResult{err: fmt.Errorf("payment status %d", response.StatusCode)}
				return
			}
			var order adminOrder
			err = json.NewDecoder(response.Body).Decode(&order)
			results <- paymentResult{response: order, err: err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.response.PaidAt == nil || second.response.PaidAt == nil ||
		!first.response.PaidAt.Equal(*second.response.PaidAt) || first.response.Status != "paid" || second.response.Status != "paid" {
		t.Fatalf("concurrent payment results differ: %+v %+v", first, second)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM guest_order_history WHERE order_number = $1 AND to_status = 'paid'", number).Scan(&count); err != nil || count != 1 {
		t.Fatalf("payment history count = %d, err = %v", count, err)
	}
	queue := catalogJSON[struct{ Orders []adminOrder }](t, admin.json(http.MethodGet, adminRoot, nil, http.StatusOK))
	if queue.Orders == nil || len(queue.Orders) != 0 {
		t.Fatalf("paid order remains in queue: %+v", queue)
	}

	beforeMidnight := time.Date(2026, 3, 16, 16, 59, 59, 0, time.UTC)
	localMidnight := beforeMidnight.Add(time.Second)
	insert("delivery", "paid", 0, &beforeMidnight)
	insert("delivery", "paid", 0, &localMidnight)
	insert("pickup", "paid", 0, &localMidnight)
	readArchive := func(date string) archiveSummary {
		response := admin.json(http.MethodGet, adminRoot+"/archive?date="+date, nil, http.StatusOK)
		return catalogJSON[struct{ Summary archiveSummary }](t, response).Summary
	}
	if summary := readArchive("2026-03-16"); summary != (archiveSummary{1, 2, 100000, 0, 1}) {
		t.Fatalf("previous Tomsk day = %+v", summary)
	}
	if summary := readArchive("2026-03-17"); summary != (archiveSummary{2, 4, 200000, 0, 1}) {
		t.Fatalf("next Tomsk day = %+v", summary)
	}
}
