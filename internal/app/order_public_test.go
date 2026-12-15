package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"torotoro/internal/config"
)

func TestGuestOrderQuoteAndRetryWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := openCatalogTestDatabase(t, ctx)
	const fee = int64(15000)
	mux := NewHandler(config.Config{}, pool)
	openTestSchedule(t, ctx, pool)

	var dishID string
	if err := pool.QueryRow(ctx, `
		WITH category AS (
			INSERT INTO menu_categories (name, published) VALUES ('Тестовая категория', true) RETURNING id
		)
		INSERT INTO menu_items (category_id, name, composition, price_kopecks, published)
		SELECT id, 'Ролл', 'Нори, рис', 99999, true FROM category
		RETURNING id::text`).Scan(&dishID); err != nil {
		t.Fatal(err)
	}
	quoteInput := orderQuoteRequest{Fulfillment: "delivery", Address: "ул. Тестовая, 10", Items: []orderItemRequest{{DishID: dishID, Quantity: 1}}}
	quote := func(input orderQuoteRequest) orderQuote {
		t.Helper()
		return requireGuestOrderJSON[orderQuote](t, guestOrderRequest(mux, http.MethodPost, "/api/v1/orders/quote",
			guestOrderJSON(t, input), "", ""), http.StatusOK)
	}
	changePrice := func(price int64) {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE menu_items SET price_kopecks = $1 WHERE id = $2::uuid", price, dishID); err != nil {
			t.Fatal(err)
		}
	}
	changeAvailability := func(available bool) {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE menu_items SET available = $1 WHERE id = $2::uuid", available, dishID); err != nil {
			t.Fatal(err)
		}
	}
	for _, price := range []int64{99999, 100000, 100001} {
		changePrice(price)
		result := quote(quoteInput)
		wantFee := int64(0)
		if price < 100000 {
			wantFee = fee
		}
		if result.SubtotalKopecks != price || result.DeliveryKopecks != wantFee || result.TotalKopecks != price+wantFee ||
			len(result.Items) != 1 || result.Items[0].LineTotalKopecks != price {
			t.Fatalf("quote at threshold %d: %+v", price, result)
		}
	}
	changePrice(99999)
	pickup := quoteInput
	pickup.Fulfillment = "pickup"
	if got := quote(pickup); got.DeliveryKopecks != 0 || got.TotalKopecks != 99999 {
		t.Fatalf("pickup quote: %+v", got)
	}
	input := orderCreateRequest{
		orderQuoteRequest: quoteInput, QuoteVersion: quote(quoteInput).Version,
		Name: "Тестовый гость", Phone: "8 (999) 000-00-01", Address: "ул. Тестовая, 10",
		Consent: true, PaymentMethod: "cash",
	}
	key, token := randomToken(), randomToken()
	create := func(input orderCreateRequest, key, token string) *httptest.ResponseRecorder {
		return guestOrderRequest(mux, http.MethodPost, "/api/v1/orders", guestOrderJSON(t, input), key, token)
	}
	if problem := requireGuestOrderJSON[catalogError](t, create(input, key, key), http.StatusBadRequest); problem.Field != "orderToken" {
		t.Fatalf("shared attempt key and status token error: %+v", problem)
	}
	invalid := input
	invalid.Phone = "123"
	if problem := requireGuestOrderJSON[catalogError](t, create(invalid, key, token), http.StatusBadRequest); problem.Field != "phone" {
		t.Fatalf("invalid phone error: %+v", problem)
	}
	invalid = input
	invalid.Address = "Томск"
	if problem := requireGuestOrderJSON[catalogError](t, create(invalid, key, token), http.StatusBadRequest); problem.Field != "address" {
		t.Fatalf("invalid address error: %+v", problem)
	}
	type quoteProblem struct{ Quote orderQuote }
	changeAvailability(false)
	changed := requireGuestOrderJSON[quoteProblem](t, create(input, key, token), http.StatusConflict)
	if !slices.Equal(changed.Quote.UnavailableDishIDs, []string{dishID}) {
		t.Fatalf("unavailable dish omitted from refreshed quote: %+v", changed)
	}
	changeAvailability(true)
	changePrice(100000)
	changed = requireGuestOrderJSON[quoteProblem](t, create(input, key, token), http.StatusConflict)
	if changed.Quote.Version == input.QuoteVersion || changed.Quote.TotalKopecks != 100000 || changed.Quote.DeliveryKopecks != 0 {
		t.Fatalf("changed price or delivery omitted from refreshed quote: %+v", changed)
	}
	input.QuoteVersion = changed.Quote.Version
	// Drop the first response as a client would when its connection is lost.
	if status := create(input, key, token).Code; status != http.StatusCreated {
		t.Fatalf("first order HTTP status = %d, want 201", status)
	}
	changePrice(100001)
	replay := requireGuestOrderJSON[orderStatus](t, create(input, key, token), http.StatusOK)
	if replay.Number <= 0 || replay.Status != "new" {
		t.Fatalf("replayed order: %+v", replay)
	}
	noName := input
	noName.Name = ""
	if same := requireGuestOrderJSON[orderStatus](t, create(noName, key, token), http.StatusOK); same.Number != replay.Number {
		t.Fatalf("obsolete name affects a new attempt's fingerprint: %+v", same)
	}
	invalid = input
	invalid.Phone = "123"
	if problem := requireGuestOrderJSON[catalogError](t, create(invalid, key, token), http.StatusConflict); problem.Field != "idempotencyKey" {
		t.Fatalf("changed invalid attempt error: %+v", problem)
	}
	if _, err := pool.Exec(ctx, "UPDATE menu_items SET name = 'Новое название' WHERE id = $1::uuid", dishID); err != nil {
		t.Fatal(err)
	}
	var savedName, savedComposition, savedPhone, savedContactName string
	var savedPrice int64
	if err := pool.QueryRow(ctx, `
		SELECT item.name, item.composition, item.unit_price_kopecks, o.phone, o.customer_name
		FROM guest_order_items item JOIN guest_orders o ON o.number = item.order_number
		WHERE o.number = $1`, replay.Number).Scan(&savedName, &savedComposition, &savedPrice, &savedPhone, &savedContactName); err != nil {
		t.Fatal(err)
	}
	if savedName != "Ролл" || savedComposition != "Нори, рис" || savedPrice != 100000 || savedPhone != "+79990000001" || savedContactName != "" {
		t.Fatal("snapshot, normalized telephone, or ignored contact name differs from the original order")
	}

	input.orderQuoteRequest = pickup
	input.Address = ""
	input.QuoteVersion = quote(pickup).Version
	parallelKey, parallelToken := randomToken(), randomToken()
	var currentInput map[string]json.RawMessage
	if err := json.Unmarshal(guestOrderJSON(t, input), &currentInput); err != nil {
		t.Fatal(err)
	}
	delete(currentInput, "name")
	payload := guestOrderJSON(t, currentInput)
	begin := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			<-begin
			responses <- guestOrderRequest(mux, http.MethodPost, "/api/v1/orders", payload, parallelKey, parallelToken)
		}()
	}
	close(begin)
	first, second := <-responses, <-responses
	if first.Code == http.StatusOK {
		first, second = second, first
	}
	parallel := requireGuestOrderJSON[orderStatus](t, first, http.StatusCreated)
	parallelReplay := requireGuestOrderJSON[orderStatus](t, second, http.StatusOK)
	if parallel.Number != parallelReplay.Number || parallel.Number == replay.Number {
		t.Fatalf("concurrent attempts returned inconsistent order numbers: %d and %d", parallel.Number, parallelReplay.Number)
	}
	for _, query := range []string{
		"SELECT count(*) FROM guest_orders",
		"SELECT count(*) FROM guest_order_attempts",
		"SELECT count(*) FROM guest_order_items",
		"SELECT count(*) FROM guest_order_history WHERE to_status = 'new'",
	} {
		var count int
		if err := pool.QueryRow(ctx, query).Scan(&count); err != nil || count != 2 {
			t.Fatalf("%s = %d, want 2: %v", query, count, err)
		}
	}

	statusURL := "/api/v1/orders/" + strconv.FormatInt(parallel.Number, 10) + "/status"
	got := guestOrderRequest(mux, http.MethodGet, statusURL, nil, "", parallelToken)
	if result := requireGuestOrderJSON[orderStatus](t, got, http.StatusOK); result.Number != parallel.Number || result.Status != "new" {
		t.Fatalf("guest status: %+v", result)
	}
	if got.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("guest status can be cached")
	}
	if bytes.Contains(got.Body.Bytes(), []byte("phone")) || bytes.Contains(got.Body.Bytes(), []byte("customer")) ||
		bytes.Contains(got.Body.Bytes(), []byte("address")) || bytes.Contains(got.Body.Bytes(), []byte(parallelToken)) {
		t.Fatal("public status exposed order contact information or access credentials")
	}
	wrong := guestOrderRequest(mux, http.MethodGet, statusURL, nil, "", token)
	missing := guestOrderRequest(mux, http.MethodGet, statusURL, nil, "", "")
	unknown := guestOrderRequest(mux, http.MethodGet, "/api/v1/orders/999999999/status", nil, "", parallelToken)
	for _, result := range []*httptest.ResponseRecorder{wrong, missing, unknown} {
		requireGuestOrderJSON[catalogError](t, result, http.StatusNotFound)
		if !bytes.Equal(result.Body.Bytes(), wrong.Body.Bytes()) {
			t.Fatal("public status distinguishes invalid access from a missing order")
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE guest_order_requests SET attempts = $1", guestOrderLimit); err != nil {
		t.Fatal(err)
	}
	limited := guestOrderRequest(mux, http.MethodGet, statusURL, nil, "", parallelToken)
	requireGuestOrderJSON[catalogError](t, limited, http.StatusTooManyRequests)
	if limited.Result().Header.Get("Retry-After") == "" {
		t.Fatal("rate limit does not advertise when to retry")
	}
}

func TestGuestOrderRetryBeforeNameRemoval(t *testing.T) {
	f := newOperationsFixture(t)
	number, token := f.seed("", "new", 90000, 0, time.Now(), nil)
	if _, err := f.pool.Exec(f.ctx, "UPDATE guest_orders SET customer_name='Прежний гость' WHERE number=$1", number); err != nil {
		t.Fatal(err)
	}
	// Match the old fingerprint exactly, including the untrimmed legacy name
	// and the order in which the old restaurant API marshaled these fields.
	payload := []byte(`{"fulfillment":"pickup","items":[{"dishId":"70000000-0000-4000-8000-000000000001","quantity":1}],"quoteVersion":"0000000000000000000000000000000000000000000000000000000000000000","name":"  Прежний гость  ","phone":"+79991112233","consent":true,"paymentMethod":"cash"}`)
	key := randomToken()
	keyBytes, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil {
		t.Fatal(err)
	}
	keyHash, requestHash := sha256.Sum256(keyBytes), sha256.Sum256(payload)
	if _, err := f.pool.Exec(f.ctx, "INSERT INTO guest_order_attempts (key_hash,request_hash,order_number) VALUES ($1,$2,$3)",
		keyHash[:], requestHash[:], number); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(config.Config{}, f.pool)
	replay := requireGuestOrderJSON[orderStatus](t,
		guestOrderRequest(handler, http.MethodPost, "/api/v1/orders", payload, key, token), http.StatusOK)
	if replay.Number != number {
		t.Fatalf("legacy replay returned a different order: %+v", replay)
	}
	var name string
	if err := f.pool.QueryRow(f.ctx, "SELECT customer_name FROM guest_orders WHERE number=$1", number).Scan(&name); err != nil || name != "Прежний гость" {
		t.Fatalf("legacy name changed during replay: %q, %v", name, err)
	}
}

func guestOrderJSON(t *testing.T, data any) []byte {
	t.Helper()
	body, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func guestOrderRequest(handler http.Handler, method, path string, body []byte, key, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	if token != "" {
		request.Header.Set("X-Order-Token", token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func requireGuestOrderJSON[T any](t *testing.T, response *httptest.ResponseRecorder, want int) T {
	t.Helper()
	if response.Code != want {
		t.Fatalf("order response status = %d, want %d: %s", response.Code, want, response.Body)
	}
	var result T
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
