package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"torotoro/internal/adminauth"
	"torotoro/internal/config"
)

type operationsFixture struct {
	t            *testing.T
	ctx          context.Context
	pool         *pgxpool.Pool
	admin, guest catalogTestClient
}

func newOperationsFixture(t *testing.T) operationsFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	pool := openCatalogTestDatabase(t, ctx)
	const password = "test operations password"
	hash, err := adminauth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO admin_accounts (username,password_hash) VALUES ('owner',$1)", hash); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(NewHandler(config.Config{MediaDir: t.TempDir()}, pool))
	t.Cleanup(server.Close)
	guest := catalogTestClient{t: t, baseURL: server.URL, client: server.Client()}
	admin, _ := signInForCatalogTest(t, guest, password)
	return operationsFixture{t, ctx, pool, admin, guest}
}

func (f operationsFixture) seed(address, status string, subtotal, fee int64, created time.Time, paid *time.Time) (int64, string) {
	f.t.Helper()
	var raw [32]byte
	_, _ = rand.Read(raw[:])
	token := sha256.Sum256(raw[:])
	var number int64
	err := f.pool.QueryRow(f.ctx, `INSERT INTO guest_orders
		(status,status_token_hash,fulfillment,customer_name,phone,address,payment_method,subtotal_kopecks,delivery_kopecks,total_kopecks,created_at,paid_at,decline_reason)
		VALUES ($1,$2,CASE WHEN $3::text='' THEN 'pickup' ELSE 'delivery' END,'Гость','+79991112233',NULLIF($3,''),'cash',$4,$5,$4::bigint+$5::bigint,$6,$7,
		CASE WHEN $1='declined' THEN 'Отказ' END) RETURNING number`, status, token[:], address, subtotal, fee, created, paid).Scan(&number)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO guest_order_items (order_number,position,dish_id,name,quantity,unit_price_kopecks)
		VALUES ($1,0,'70000000-0000-4000-8000-000000000001','Роллы',1,$2)`, number, subtotal); err != nil {
		f.t.Fatal(err)
	}
	return number, base64.RawURLEncoding.EncodeToString(raw[:])
}

func TestShiftReportMatchesArchiveAndCSV(t *testing.T) {
	f := newOperationsFixture(t)
	tomsk, err := time.LoadLocation("Asia/Tomsk")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 3, 17, 0, 0, 0, 0, tomsk)
	end := day.AddDate(0, 0, 1)
	paid := day.Add(time.Hour)
	f.seed("Иглаково", "paid", 90000, 20000, day.Add(-time.Hour), &day)
	f.seed("Северск", "paid", 90000, 15000, day, &paid)
	f.seed("", "accepted", 40000, 0, day, nil)
	declined, _ := f.seed("", "declined", 30000, 0, day, nil)
	f.seed("", "paid", 70000, 0, day, &end)
	const path = "/api/v1/admin/orders/report"
	const query = "?date=2026-03-17"
	f.guest.json(http.MethodGet, path+query, nil, http.StatusUnauthorized)
	f.admin.json(http.MethodGet, path+"?date=no", nil, http.StatusBadRequest)
	f.admin.json(http.MethodGet, path+query+"&status=invalid", nil, http.StatusBadRequest)
	report := catalogJSON[shiftReport](t, f.admin.json(http.MethodGet, path+query, nil, http.StatusOK))
	got := report.Summary
	if len(report.Orders) != 5 || got.OrderCount != 4 || got.OrderedKopecks != 245000 || got.PaidCount != 2 || got.RevenueKopecks != 215000 ||
		got.AveragePaidKopecks != 107500 || got.DeclinedCount != 1 || len(got.PopularDishes) != 1 || got.PopularDishes[0].Quantity != 2 {
		t.Fatalf("unexpected shift report: %+v", report)
	}
	archive := catalogJSON[struct{ Summary archiveSummary }](t, f.admin.json(http.MethodGet, "/api/v1/admin/orders/archive"+query, nil, http.StatusOK))
	if archive.Summary.RevenueKopecks != got.RevenueKopecks || archive.Summary.OrderCount != got.PaidCount {
		t.Fatalf("report differs from archive: %+v vs %+v", got, archive)
	}
	csvResponse := f.admin.json(http.MethodGet, path+".csv"+query, nil, http.StatusOK)
	rows, err := csv.NewReader(bytes.NewReader(csvResponse.body)).ReadAll()
	if err != nil || len(rows) != 6 {
		t.Fatalf("CSV rows: %v, %v", rows, err)
	}
	var orderedTotal, paidTotal int64
	for _, row := range rows[1:] {
		ordered, err := strconv.ParseInt(row[5], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		collected, err := strconv.ParseInt(row[6], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		orderedTotal += ordered
		paidTotal += collected
	}
	if orderedTotal != got.OrderedKopecks || paidTotal != got.RevenueKopecks {
		t.Fatalf("CSV totals %d/%d vs report %+v", orderedTotal, paidTotal, got)
	}
	for _, filter := range []string{"&q=" + url.QueryEscape(fmt.Sprintf("№%d", declined)), "&q=" + url.QueryEscape("8 (999) 111-22-33") + "&status=declined&fulfillment=pickup"} {
		filtered := catalogJSON[shiftReport](t, f.admin.json(http.MethodGet, path+query+filter, nil, http.StatusOK))
		if len(filtered.Orders) != 1 || filtered.Orders[0].Number != declined {
			t.Fatalf("filter %s: %+v", filter, filtered)
		}
	}
	f.admin.json(http.MethodGet, path, nil, http.StatusBadRequest)
	allQuery := "?q=" + url.QueryEscape("8 (999) 111-22-33")
	allDates := catalogJSON[shiftReport](t, f.admin.json(http.MethodGet, path+allQuery, nil, http.StatusOK))
	if allDates.Date != "" || allDates.Summary.OrderCount != 5 || allDates.Summary.OrderedKopecks != 355000 ||
		allDates.Summary.PaidCount != 3 || allDates.Summary.RevenueKopecks != 285000 {
		t.Fatalf("all dates: %+v", allDates)
	}
	onlyNumber := "?q=" + url.QueryEscape(fmt.Sprintf("№%d", declined))
	byNumber := catalogJSON[shiftReport](t, f.admin.json(http.MethodGet, path+onlyNumber, nil, http.StatusOK))
	if len(byNumber.Orders) != 1 || byNumber.Orders[0].Number != declined {
		t.Fatalf("all dates by number: %+v", byNumber)
	}
	searchCSV := f.admin.json(http.MethodGet, path+".csv"+onlyNumber, nil, http.StatusOK)
	rows, err = csv.NewReader(bytes.NewReader(searchCSV.body)).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][0] != strconv.FormatInt(declined, 10) || rows[1][5] != "30000" || rows[1][6] != "0" {
		t.Fatalf("all dates CSV: %+v %v", rows, err)
	}
}

func TestOperationsFeesAuditAndConcurrentAcceptance(t *testing.T) {
	f := newOperationsFixture(t)
	now := time.Now().UTC()
	tomsk, err := time.LoadLocation("Asia/Tomsk")
	if err != nil {
		t.Fatal(err)
	}
	const tariffURL = "/api/v1/admin/delivery-tariff"
	initial := catalogJSON[cityTariff](t, f.admin.json(http.MethodGet, tariffURL, nil, http.StatusOK))
	if initial.CityFeeKopecks != 15000 {
		t.Fatalf("initial city tariff: %+v", initial)
	}
	f.admin.json(http.MethodPut, tariffURL, cityTariff{17500}, http.StatusOK)
	current := catalogJSON[cityTariff](t, f.admin.json(http.MethodGet, tariffURL, nil, http.StatusOK))
	if current.CityFeeKopecks != 17500 {
		t.Fatalf("updated city tariff: %+v", current)
	}
	newCheckpoint, token := f.seed("КПП № 7", "new", 90000, 20000, now, nil)
	const prefix = "/api/v1/admin/orders/"
	feeURL := func(number int64) string { return prefix + strconv.FormatInt(number, 10) + "/delivery-fee" }
	adjust := map[string]any{"mode": "checkpoint", "reason": "Гость подтвердил цену", "deliveryKopecks": 25000, "consent": false}
	f.admin.json(http.MethodPost, feeURL(newCheckpoint), adjust, http.StatusBadRequest)
	adjust["consent"] = true
	got := catalogJSON[adminOrder](t, f.admin.json(http.MethodPost, feeURL(newCheckpoint), adjust, http.StatusOK))
	if got.TotalKopecks != 115000 || got.DeliveryMessage == nil || !got.CanAdjustCheckpointFee {
		t.Fatalf("adjusted order: %+v", got)
	}
	waived := catalogJSON[adminOrder](t, f.admin.json(http.MethodPost, feeURL(newCheckpoint), map[string]string{"mode": "waive"}, http.StatusOK))
	if waived.TotalKopecks != 90000 || waived.DeliveryKopecks != 0 || waived.DeliveryMessage == nil || waived.CanAdjustCheckpointFee {
		t.Fatalf("waived order: %+v", waived)
	}
	f.admin.json(http.MethodPost, feeURL(newCheckpoint), map[string]string{"mode": "waive"}, http.StatusOK)
	request, err := http.NewRequestWithContext(f.ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/orders/%d/status", f.guest.baseURL, newCheckpoint), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Order-Token", token)
	res, err := f.guest.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var guest struct {
		TotalKopecks    int64
		DeliveryMessage string
	}
	err = json.NewDecoder(res.Body).Decode(&guest)
	res.Body.Close()
	if err != nil || res.StatusCode != http.StatusOK || guest.TotalKopecks != 90000 || guest.DeliveryMessage != "Доставка для Вас будет бесплатная" {
		t.Fatalf("guest status: %+v, %v", guest, err)
	}
	ordinary, _ := f.seed("Северск, улица Мира, 1", "new", 90000, 15000, now, nil)
	free, _ := f.seed("Сосновский КПП", "new", 100000, 0, now, nil)
	f.admin.json(http.MethodPost, feeURL(ordinary), adjust, http.StatusConflict)
	f.admin.json(http.MethodPost, feeURL(free), adjust, http.StatusConflict)
	f.admin.json(http.MethodPost, feeURL(ordinary), map[string]string{"mode": "waive"}, http.StatusOK)
	raceOrder, _ := f.seed("Центральный КПП", "new", 90000, 20000, now, nil)
	invoke := func(path string, data any, done chan<- int) {
		body, err := json.Marshal(data)
		if err != nil {
			done <- 0
			return
		}
		req, err := http.NewRequestWithContext(f.ctx, http.MethodPost, f.admin.baseURL+path, bytes.NewReader(body))
		if err != nil {
			done <- 0
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", f.admin.csrf)
		resp, err := f.admin.client.Do(req)
		if err != nil {
			done <- 0
			return
		}
		defer resp.Body.Close()
		done <- resp.StatusCode
	}
	adjusted, accepted := make(chan int, 1), make(chan int, 1)
	go invoke(feeURL(raceOrder), adjust, adjusted)
	go invoke(fmt.Sprintf("%s%d/decision", prefix, raceOrder), map[string]string{"decision": "accept"}, accepted)
	adjustStatus, acceptStatus := <-adjusted, <-accepted
	if acceptStatus != 200 || (adjustStatus != 200 && adjustStatus != 409) {
		t.Fatalf("concurrent responses: fee %d, accept %d", adjustStatus, acceptStatus)
	}
	f.admin.json(http.MethodPost, feeURL(raceOrder), adjust, http.StatusConflict)
	var fee int64
	var changes int
	if err := f.pool.QueryRow(f.ctx, `SELECT delivery_kopecks,(SELECT count(*) FROM operations_tariff_audit WHERE order_number=$1)
		FROM guest_orders WHERE number=$1 AND status='accepted'`, raceOrder).Scan(&fee, &changes); err != nil {
		t.Fatal(err)
	}
	if (adjustStatus == 200 && (fee != 25000 || changes != 1)) || (adjustStatus == 409 && (fee != 20000 || changes != 0)) {
		t.Fatalf("racing transaction status %d, saved fee %d, audit rows %d", adjustStatus, fee, changes)
	}
	var count int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM operations_tariff_audit WHERE order_number=$1 AND
		((action='checkpoint' AND consent AND reason<>'' AND old_total_kopecks=110000 AND new_total_kopecks=115000)
		  OR (action='waive' AND old_total_kopecks=115000 AND new_total_kopecks=90000))`, newCheckpoint).Scan(&count); err != nil || count != 2 {
		t.Fatalf("adjustment audit rows %d (%v)", count, err)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO menu_audit (admin_id,entity_type,entity_id,action,before_state,after_state)
		SELECT id,'dish',gen_random_uuid(),'update','{"name":"Роллы","priceKopecks":100}','{"name":"Роллы","priceKopecks":500}' FROM admin_accounts`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO menu_audit (admin_id,entity_type,entity_id,action,before_state,after_state)
		SELECT id,'dish',gen_random_uuid(),'update','{"name":"Роллы","priceKopecks":500}','{"name":"Роллы","priceKopecks":500,"discountPriceKopecks":455}' FROM admin_accounts`); err != nil {
		t.Fatal(err)
	}
	audit := catalogJSON[struct{ Entries []shiftAuditEntry }](t, f.admin.json(http.MethodGet, prefix+"audit?date="+now.In(tomsk).Format(time.DateOnly), nil, http.StatusOK))
	actions := map[string]bool{}
	var discountVisible bool
	for _, entry := range audit.Entries {
		actions[entry.Action] = true
		if entry.Action == "menu_price" && strings.Contains(entry.Detail, "скидкой") && strings.Contains(entry.Detail, "455") {
			discountVisible = true
		}
		if entry.Actor != "owner" || entry.At.IsZero() || strings.TrimSpace(entry.Detail) == "" {
			t.Fatalf("incomplete audit entry: %+v", entry)
		}
	}
	if !discountVisible {
		t.Error("audit does not show the discounted price")
	}
	for _, action := range []string{"waive", "checkpoint", "city_tariff", "order_status", "menu_price"} {
		if !actions[action] {
			t.Errorf("missing audit action %s", action)
		}
	}
}
