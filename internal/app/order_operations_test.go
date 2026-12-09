package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"torotoro/internal/adminauth"
	"torotoro/internal/config"
)

func openTestSchedule(t *testing.T, ctx context.Context, db catalogDatabase) restaurantSchedule {
	t.Helper()
	s := restaurantSchedule{
		Weekly: map[string]*openingHours{}, Exceptions: map[string]*openingHours{},
		PreordersEnabled: true, PreordersWhenClosed: true, IntervalMinutes: 15, ContactPhone: "+7 909 542-77-74",
	}
	for day := 1; day <= 7; day++ {
		s.Weekly[strconv.Itoa(day)] = &openingHours{Open: "00:00", Close: "24:00"}
	}
	if _, err := db.Exec(ctx, "UPDATE restaurant_schedule SET settings = $1 WHERE singleton", s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestScheduleBoundariesInTomsk(t *testing.T) {
	s := restaurantSchedule{Weekly: map[string]*openingHours{"2": {Open: "14:00", Close: "23:00"}},
		Exceptions: map[string]*openingHours{}, PrepMinutes: 40, IntervalMinutes: 15, PreordersEnabled: true}
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, tomsk) // Tuesday
	for _, tt := range []struct {
		minute int
		open   bool
	}{{839, false}, {840, true}, {22*60 + 20, true}, {22*60 + 21, false}, {23 * 60, false}} {
		now := day.Add(time.Duration(tt.minute) * time.Minute)
		a := s.available(now.UTC(), day)
		if a.AcceptingNow != tt.open {
			t.Errorf("%s acceptingNow = %t", now, a.AcceptingNow)
		}
	}
	now := day.Add(13 * time.Hour)
	if len(s.available(now, day).Slots) != 0 {
		t.Fatal("closed restaurant offered slots without permission")
	}
	s.PreordersWhenClosed = true
	a := s.available(now, day)
	if len(a.Slots) == 0 || !a.Slots[0].Equal(day.Add(14*time.Hour+45*time.Minute)) {
		t.Fatalf("first slot with preparation: %+v", a)
	}
	if _, err := s.checkTime(now, a.Slots[0].Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.checkTime(day.Add(14*time.Hour+6*time.Minute), a.Slots[0].Format(time.RFC3339)); err == nil {
		t.Fatal("expired interval accepted")
	}
	s.Exceptions[a.Date] = nil
	if a := s.available(now, day); len(a.Slots) != 0 || a.AcceptingNow || !strings.Contains(a.Schedule, "выходной") {
		t.Fatalf("closure exception: %+v", a)
	}
	s.Exceptions[a.Date] = &openingHours{"12:00", "15:00"}
	if a := s.available(now, day); len(a.Slots) == 0 || !a.AcceptingNow {
		t.Fatalf("special opening hours: %+v", a)
	}
	s.PreordersEnabled = false
	if a := s.available(now, day); len(a.Slots) != 0 || !a.AcceptingNow {
		t.Fatalf("ASAP with preorders disabled: %+v", a)
	}
	s.Paused = true
	if a := s.available(now, day); len(a.Slots) != 0 || a.AcceptingNow || a.PreordersEnabled {
		t.Fatalf("manual pause: %+v", a)
	}
}

func TestDeliveryQuoteAndStoredTotal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := openCatalogTestDatabase(t, ctx)
	openTestSchedule(t, ctx, pool)
	handler := NewHandler(config.Config{}, pool)
	var dish string
	if err := pool.QueryRow(ctx, `WITH c AS (INSERT INTO menu_categories(name,published) VALUES('Меню',true) RETURNING id)
		INSERT INTO menu_items(category_id,name,price_kopecks,published) SELECT id,'Ролл',90000,true FROM c RETURNING id::text`).Scan(&dish); err != nil {
		t.Fatal(err)
	}
	items := []orderItemRequest{{DishID: dish, Quantity: 1}}
	quote := func(input orderQuoteRequest) orderQuote {
		t.Helper()
		return requireGuestOrderJSON[orderQuote](t, guestOrderRequest(handler, "POST", "/api/v1/orders/quote", guestOrderJSON(t, input), "", ""), 200)
	}
	create := func(input orderQuoteRequest, version string) *httptest.ResponseRecorder {
		t.Helper()
		body := orderCreateRequest{orderQuoteRequest: input, Address: input.Address, QuoteVersion: version, Name: "Гость", Phone: "+79991112233", Consent: true, PaymentMethod: "cash"}
		return guestOrderRequest(handler, "POST", "/api/v1/orders", guestOrderJSON(t, body), randomToken(), randomToken())
	}
	for _, price := range []int64{90_000, 100_000, 105_000} {
		if _, err := pool.Exec(ctx, "UPDATE menu_items SET price_kopecks=$1", price); err != nil {
			t.Fatal(err)
		}
		for _, place := range []struct {
			address string
			fee     int64
		}{
			{"Северск, ул. Ленина, 10", 15000}, {"Иглаково, ул. Ленина, 5", 20000}, {"Сосновский КПП", 20000}, {"Центральный КПП", 20000}, {"кпп №4", 20000},
		} {
			input := orderQuoteRequest{Fulfillment: "delivery", Items: items, Address: place.address}
			q := quote(input)
			want := place.fee
			if price >= 100000 {
				want = 0
			}
			if q.DeliveryKopecks != want || q.TotalKopecks != price+want {
				t.Fatalf("%s, %d: %+v", place.address, price, q)
			}
			order := requireGuestOrderJSON[orderStatus](t, create(input, q.Version), 201)
			if order.TotalKopecks != q.TotalKopecks || order.DeliveryKopecks != want {
				t.Fatalf("saved sums differ from quote: %+v", order)
			}
		}
	}
	input := orderQuoteRequest{Fulfillment: "delivery", Items: items, Address: "КПП"}
	before := quote(input)
	if _, err := pool.Exec(ctx, "UPDATE menu_items SET discount_price_kopecks=95000"); err != nil {
		t.Fatal(err)
	}
	changed := requireGuestOrderJSON[struct{ Quote orderQuote }](t, create(input, before.Version), 409).Quote
	if changed.SubtotalKopecks != 95000 || changed.DeliveryKopecks != 20000 || changed.TotalKopecks != 115000 {
		t.Fatalf("discounted quote: %+v", changed)
	}
	accepted := requireGuestOrderJSON[orderStatus](t, create(input, changed.Version), 201)
	if accepted.TotalKopecks != 115000 {
		t.Fatalf("discounted order: %+v", accepted)
	}
	input.Address = "Ленина, 10"
	ordinary := quote(input)
	input.Address = "Центральный КПП"
	moved := requireGuestOrderJSON[struct{ Quote orderQuote }](t, create(input, ordinary.Version), 409).Quote
	if moved.TotalKopecks != 115000 || moved.Version == ordinary.Version {
		t.Fatalf("address change: %+v", moved)
	}
	input.Address = "г. Томск, Ленина, 1"
	errAddress := requireGuestOrderJSON[catalogError](t, guestOrderRequest(handler, "POST", "/api/v1/orders/quote", guestOrderJSON(t, input), "", ""), 400)
	if errAddress.Field != "address" || !strings.Contains(errAddress.Message, "909") {
		t.Fatalf("outside area: %+v", errAddress)
	}
}

func TestDeliveryAddressForms(t *testing.T) {
	for _, address := range []string{"Сосновский КПП", "встреча у кпп-12", "г. Северск, Ленина, 10", "Ленина, дом 10",
		"Томская область, Северск, Коммунистический проспект, 49Б", "с. Иглаково, ул. Ленина, 5"} {
		if err := validateDeliveryAddress(address, "+79000000000", true); err != nil {
			t.Errorf("rejected local delivery %q: %v", address, err)
		}
	}
	for _, address := range []string{"", "улица Ленина", "г. Томск, КПП-2", "Томск, Ленина 10", "п. Самусь, ул. Ленина, 5", "а1"} {
		if err := validateDeliveryAddress(address, "+79000000000", true); err == nil {
			t.Errorf("accepted unclear or out-of-area address %q", address)
		}
	}
}

func TestScheduleAPIAndRevalidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := openCatalogTestDatabase(t, ctx)
	initial := openTestSchedule(t, ctx, pool)
	server := httptest.NewTLSServer(NewHandler(config.Config{}, pool))
	defer server.Close()
	guest := catalogTestClient{t: t, baseURL: server.URL, client: server.Client()}
	const endpoint = "/api/v1/admin/operations/schedule"
	const availability = "/api/v1/order-availability"
	guest.json(http.MethodPut, endpoint, initial, 401)
	hash, err := adminauth.HashPassword("schedule test password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO admin_accounts(username,password_hash) VALUES ('owner',$1)", hash); err != nil {
		t.Fatal(err)
	}
	admin, _ := signInForCatalogTest(t, guest, "schedule test password")
	read := catalogJSON[restaurantSchedule](t, admin.json("GET", endpoint, nil, 200))
	if err := read.validate(); err != nil {
		t.Fatal(err)
	}
	now := catalogJSON[availabilityResult](t, guest.json("GET", availability, nil, 200))
	if !now.AcceptingNow {
		t.Fatalf("open schedule: %+v", now)
	}
	day, err := time.ParseInLocation(time.DateOnly, now.Today, tomsk)
	if err != nil {
		t.Fatal(err)
	}
	tomorrow := day.AddDate(0, 0, 1).Format(time.DateOnly)
	selectedURL := availability + "?date=" + tomorrow
	initial.Exceptions[now.Today] = nil
	initial.PreordersWhenClosed = false
	admin.json("PUT", endpoint, initial, 200)
	if closed := catalogJSON[availabilityResult](t, guest.json("GET", selectedURL, nil, 200)); closed.AcceptingNow || len(closed.Slots) != 0 {
		t.Fatalf("closed: %+v", closed)
	}
	initial.PreordersWhenClosed = true
	initial.Exceptions[tomorrow] = &openingHours{"14:00", "16:00"}
	admin.json("PUT", endpoint, initial, 200)
	next := catalogJSON[availabilityResult](t, guest.json("GET", selectedURL, nil, 200))
	if len(next.Slots) == 0 || next.Slots[0].Hour() != 14 {
		t.Fatalf("future slots: %+v", next)
	}
	var dishID string
	if err := pool.QueryRow(ctx, `WITH c AS (INSERT INTO menu_categories(name,published) VALUES('Меню',true) RETURNING id)
		INSERT INTO menu_items(category_id,name,price_kopecks,published) SELECT id,'Ролл',10000,true FROM c RETURNING id::text`).Scan(&dishID); err != nil {
		t.Fatal(err)
	}
	in := orderQuoteRequest{Fulfillment: "pickup", Items: []orderItemRequest{{dishID, 1}}, ScheduledFor: next.Slots[0].Format(time.RFC3339)}
	q := catalogJSON[orderQuote](t, guest.json("POST", "/api/v1/orders/quote", in, 200))
	body := orderCreateRequest{orderQuoteRequest: in, QuoteVersion: q.Version, Name: "Гость", Phone: "+79991234567", Consent: true, PaymentMethod: "card"}
	place := func() *httptest.ResponseRecorder {
		return guestOrderRequest(server.Config.Handler, "POST", "/api/v1/orders", guestOrderJSON(t, body), randomToken(), randomToken())
	}
	created := requireGuestOrderJSON[orderStatus](t, place(), 201)
	if created.ScheduledFor == nil || !created.ScheduledFor.Equal(next.Slots[0]) {
		t.Fatalf("selected time not saved: %+v", created)
	}
	initial.Paused = true
	admin.json("PUT", endpoint, initial, 200)
	paused := requireGuestOrderJSON[catalogError](t, place(), 409)
	if paused.Field != "scheduledFor" || !strings.Contains(paused.Message, "приостановил") {
		t.Fatalf("paused after quote: %+v", paused)
	}
	initial.Paused = false
	initial.Exceptions[tomorrow] = nil
	admin.json("PUT", endpoint, initial, 200)
	if noSlot := requireGuestOrderJSON[catalogError](t, place(), 409); noSlot.Field != "scheduledFor" {
		t.Fatalf("withdrawn slot: %+v", noSlot)
	}
}
