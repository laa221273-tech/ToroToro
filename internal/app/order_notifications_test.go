package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"
	"time"

	"torotoro/internal/config"
)

func TestOrderNotificationsRequireExplicitConfiguration(t *testing.T) {
	for _, cfg := range []config.Config{
		{},
		{TelegramBotToken: "test"},
		{TelegramBotToken: "test", TelegramChatID: "test-chat", TelegramAdminURL: "http://restaurant.example/admin/"},
		{TelegramBotToken: "test", TelegramChatID: "test-chat", TelegramAdminURL: "https://restaurant.example/admin/?token=private"},
	} {
		// Inactive configurations return before touching the database or network.
		RunOrderNotifications(context.Background(), nil, cfg)
	}
}

func TestOrderNotificationSurvivesUnavailableTelegramAndRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := openCatalogTestDatabase(t, ctx)
	const insert = `INSERT INTO guest_orders(status_token_hash,fulfillment,customer_name,phone,payment_method,
		subtotal_kopecks,delivery_kopecks,total_kopecks)
		VALUES(decode(repeat('01',32),'hex'),'pickup','Тест','+79990000000','cash',90000,0,90000) RETURNING number`
	var number int64
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, insert).Scan(&number); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM order_notifications").Scan(&count); err != nil || count != 0 {
		t.Fatalf("rolled-back order queued: %d, %v", count, err)
	}
	if err := pool.QueryRow(ctx, insert).Scan(&number); err != nil {
		t.Fatal(err)
	}

	testChat, panel := "isolated-test-chat", "https://restaurant.example/admin/"
	orderNumber := strconv.FormatInt(number, 10)
	attempted := make(chan map[string]string, 2)
	fakeTelegram := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		attempted <- payload
		if len(attempted) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"ok":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer fakeTelegram.Close()
	newWorker := func() notificationQueue {
		sender := telegramSender{client: fakeTelegram.Client(), endpoint: fakeTelegram.URL, adminURL: panel, chatID: testChat}
		return notificationQueue{db: pool, deliver: sender.send}
	}
	process := func(worker notificationQueue, want bool) {
		t.Helper()
		if processed, err := worker.processOne(ctx); err != nil || processed != want {
			t.Fatalf("processed %t (want %t): %v", processed, want, err)
		}
	}
	worker := newWorker()
	process(worker, true)
	process(worker, false) // The failed send is backed off, independent of order acceptance.
	orders, err := (orderAPI{db: pool}).listAdminOrders(ctx, " WHERE o.status='new'")
	if err != nil || len(orders) != 1 || orders[0].Number != number {
		t.Fatalf("operator queue: %v, %v", orders, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE order_notifications SET next_attempt_at=now() WHERE order_number=$1", number); err != nil {
		t.Fatal(err)
	}
	restarted := newWorker()
	process(restarted, true)
	process(restarted, false)
	// No guest contacts, status token or credentials are passed in either message.
	want := map[string]string{"chat_id": testChat, "text": "Новый заказ №" + orderNumber + "\n" + panel + "?order=" + orderNumber}
	if len(attempted) != 2 {
		t.Fatalf("%d sends", len(attempted))
	}
	for range 2 {
		if got := <-attempted; !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected payload: %v", got)
		}
	}
	var results []string
	err = pool.QueryRow(ctx, "SELECT array_agg(result ORDER BY attempt) FROM order_notification_attempts WHERE order_number=$1", number).Scan(&results)
	if err != nil || !reflect.DeepEqual(results, []string{"telegram_response_503", "sent"}) {
		t.Fatalf("persisted attempts %v: %v", results, err)
	}
}
