package app

import (
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"torotoro/internal/config"
)

func TestOrderWindowAndChangingSlotInterval(t *testing.T) {
	s := restaurantSchedule{
		Weekly:           map[string]*openingHours{},
		Exceptions:       map[string]*openingHours{},
		PreordersEnabled: true,
		PrepMinutes:      40,
		IntervalMinutes:  15,
		OrderWindow:      &openingHours{Open: "08:00", Close: "22:00"},
		IntervalChange:   &slotIntervalChange{From: "17:00", Minutes: 10},
	}
	for day := 1; day <= 7; day++ {
		s.Weekly[strconv.Itoa(day)] = &openingHours{Open: "14:00", Close: "23:00"}
	}
	at := func(hour, minute int) time.Time {
		return time.Date(2026, 3, 16, hour, minute, 0, 0, tomsk)
	}
	today, tomorrow := at(0, 0), at(0, 0).AddDate(0, 0, 1)
	before := s.available(at(7, 59), today)
	if before.AcceptingNow || before.PreordersEnabled || len(before.Slots) != 0 {
		t.Fatalf("before submissions open: %+v", before)
	}
	morning := s.available(at(8, 0), today)
	if morning.AcceptingNow || !morning.PreordersEnabled || len(morning.Slots) != 49 {
		t.Fatalf("morning preorder grid: %+v", morning)
	}
	if morning.Slots[0] != at(14, 0) || morning.Slots[11] != at(16, 45) ||
		morning.Slots[12] != at(17, 0) || morning.Slots[13] != at(17, 10) ||
		morning.Slots[48] != at(23, 0) || slices.Contains(morning.Slots, at(17, 15)) {
		t.Fatalf("incorrect grid around opening, changeover or closing: %v", morning.Slots)
	}
	if exact := s.available(at(13, 20), today); exact.Slots[0] != at(14, 0) {
		t.Fatalf("exact preparation boundary: %+v", exact)
	}
	if late := s.available(at(13, 20).Add(time.Second), today); late.Slots[0] != at(14, 15) {
		t.Fatalf("expired first slot: %+v", late)
	}
	if nextDay := s.available(at(8, 0), tomorrow); len(nextDay.Slots) != 49 || nextDay.Slots[0].Format("15:04") != "14:00" {
		t.Fatalf("next day preorder grid: %+v", nextDay)
	}
	if _, err := s.checkTime(at(8, 0), at(17, 15).Format(time.RFC3339)); err == nil {
		t.Fatal("out-of-grid time was accepted")
	}
	closingSlot := at(23, 0).Format(time.RFC3339)
	if _, err := s.checkTime(at(21, 59), closingSlot); err != nil {
		t.Fatalf("last slot before cutoff: %v", err)
	}
	if _, err := s.checkTime(at(21, 59), ""); err != nil {
		t.Fatalf("immediate order before cutoff: %v", err)
	}
	closed := s.available(at(22, 0), tomorrow)
	if closed.PreordersEnabled || closed.AcceptingNow || len(closed.Slots) != 0 {
		t.Fatalf("submissions at cutoff: %+v", closed)
	}
	if _, err := s.checkTime(at(22, 0), closingSlot); err == nil {
		t.Fatal("scheduled order was accepted at cutoff")
	}
	if _, err := s.checkTime(at(22, 0), ""); err == nil {
		t.Fatal("immediate order was accepted at cutoff")
	}

	s.Exceptions[today.Format(time.DateOnly)] = &openingHours{Open: "14:00", Close: "17:00"}
	if ended := s.available(at(17, 1), tomorrow); ended.PreordersEnabled {
		t.Fatalf("exception ignores disabled closed-period ordering: %+v", ended)
	}
	s.PreordersWhenClosed = true
	if ended := s.available(at(17, 1), tomorrow); ended.AcceptingNow || !ended.PreordersEnabled {
		t.Fatalf("exception ignores enabled closed-period ordering: %+v", ended)
	}
	s.Paused = true
	if paused := s.available(at(8, 0), tomorrow); paused.AcceptingNow || paused.PreordersEnabled || len(paused.Slots) != 0 {
		t.Fatalf("pause does not block scheduled orders: %+v", paused)
	}
}

func TestOrderWindowSettingsAndCheckoutRevalidation(t *testing.T) {
	f := newOperationsFixture(t)
	const settingsPath = "/api/v1/admin/operations/schedule"
	const availabilityPath = "/api/v1/order-availability"
	initial := catalogJSON[restaurantSchedule](t, f.admin.json(http.MethodGet, settingsPath, nil, http.StatusOK))
	if initial.OrderWindow == nil || *initial.OrderWindow != (openingHours{Open: "08:00", Close: "22:00"}) ||
		initial.IntervalChange == nil || *initial.IntervalChange != (slotIntervalChange{From: "17:00", Minutes: 10}) ||
		initial.IntervalMinutes != 15 || !initial.PreordersEnabled {
		t.Fatalf("migrated order settings: %+v", initial)
	}

	legacy := initial
	legacy.OrderWindow, legacy.IntervalChange = nil, nil
	preserved := catalogJSON[restaurantSchedule](t, f.admin.json(http.MethodPut, settingsPath, legacy, http.StatusOK))
	if preserved.OrderWindow == nil || *preserved.OrderWindow != *initial.OrderWindow ||
		preserved.IntervalChange == nil || *preserved.IntervalChange != *initial.IntervalChange {
		t.Fatalf("legacy update cleared new settings: %+v", preserved)
	}
	allDay := initial
	allDay.OrderWindow = &openingHours{Open: "00:00", Close: "24:00"}
	allDay.PreordersWhenClosed = true
	f.admin.json(http.MethodPut, settingsPath, allDay, http.StatusOK)
	var now time.Time
	if err := f.pool.QueryRow(f.ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	date := now.In(tomsk).AddDate(0, 0, 1).Format(time.DateOnly)
	available := catalogJSON[availabilityResult](t, f.guest.json(http.MethodGet, availabilityPath+"?date="+date, nil, http.StatusOK))
	if len(available.Slots) != 49 || available.Slots[13].In(tomsk).Format("15:04") != "17:10" {
		t.Fatalf("public availability grid: %+v", available)
	}
	var itemID string
	if err := f.pool.QueryRow(f.ctx, `
		WITH category AS (INSERT INTO menu_categories(name,published) VALUES('Меню',true) RETURNING id)
		INSERT INTO menu_items(category_id,name,price_kopecks,published)
		SELECT id,'Ролл',90000,true FROM category RETURNING id::text`).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(config.Config{}, f.pool)
	selection := orderQuoteRequest{
		Fulfillment: "pickup", Items: []orderItemRequest{{DishID: itemID, Quantity: 1}},
		ScheduledFor: available.Slots[13].Format(time.RFC3339),
	}
	const quotePath = "/api/v1/orders/quote"
	quoteBody := guestOrderJSON(t, selection)
	quote := requireGuestOrderJSON[orderQuote](t, guestOrderRequest(handler, http.MethodPost, quotePath, quoteBody, "", ""), http.StatusOK)
	order := orderCreateRequest{orderQuoteRequest: selection, QuoteVersion: quote.Version,
		Phone: "+79991112233", Consent: true, PaymentMethod: "cash"}
	if hour := now.In(tomsk).Hour(); hour >= 11 && hour <= 13 {
		allDay.OrderWindow = &openingHours{Open: "00:00", Close: "01:00"}
	} else {
		allDay.OrderWindow = &openingHours{Open: "12:00", Close: "13:00"}
	}
	f.admin.json(http.MethodPut, settingsPath, allDay, http.StatusOK)
	for _, response := range []struct {
		path, key, token string
		body             []byte
	}{
		{quotePath, "", "", quoteBody},
		{"/api/v1/orders", randomToken(), randomToken(), guestOrderJSON(t, order)},
	} {
		problem := requireGuestOrderJSON[catalogError](t, guestOrderRequest(handler, http.MethodPost, response.path,
			response.body, response.key, response.token), http.StatusConflict)
		if problem.Field != "scheduledFor" {
			t.Fatalf("intake window did not revalidate %s: %+v", response.path, problem)
		}
	}
	var orderCount int
	if err := f.pool.QueryRow(f.ctx, "SELECT count(*) FROM guest_orders").Scan(&orderCount); err != nil || orderCount != 0 {
		t.Fatalf("closed-window order was saved: %d, %v", orderCount, err)
	}
	cleared := catalogJSON[restaurantSchedule](t, f.admin.json(http.MethodPut, settingsPath, struct {
		restaurantSchedule
		OrderWindow    *openingHours       `json:"orderWindow"`
		IntervalChange *slotIntervalChange `json:"intervalChange"`
	}{restaurantSchedule: initial}, http.StatusOK))
	if cleared.OrderWindow != nil || cleared.IntervalChange != nil {
		t.Fatalf("explicit null did not clear optional settings: %+v", cleared)
	}
}
