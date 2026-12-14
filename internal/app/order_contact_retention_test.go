package app

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"torotoro/internal/config"
)

func retentionPath(number int64) string {
	return fmt.Sprintf("/api/v1/admin/orders/%d/contact-retention", number)
}

func TestOrderContactRetentionManual(t *testing.T) {
	f := newOperationsFixture(t)
	now := time.Now().UTC()
	created, paid := now.Add(-2*time.Hour), now.Add(-time.Hour)
	const address = "ул. Проверочная, 99"
	number, token := f.seed(address, "paid", 90000, 15000, created, &paid)
	path := retentionPath(number)
	reason := "purpose_ended"
	f.guest.json(http.MethodGet, path, nil, http.StatusUnauthorized)
	f.guest.json(http.MethodPost, path+"/erase", nil, http.StatusUnauthorized)
	noCSRF := f.admin
	noCSRF.csrf = ""
	noCSRF.json(http.MethodPut, path, map[string]string{"reason": reason}, http.StatusForbidden)
	noCSRF.json(http.MethodPost, path+"/erase", nil, http.StatusForbidden)
	f.admin.json(http.MethodPost, path+"/erase", nil, http.StatusConflict)
	f.admin.json(http.MethodPut, path, map[string]any{"reason": reason, "effectiveAt": paid.Add(-time.Minute)}, http.StatusBadRequest)
	f.admin.json(http.MethodPut, path, map[string]any{"reason": reason, "effectiveAt": now.Add(time.Hour)}, http.StatusBadRequest)

	key := randomToken()
	keyBytes, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil {
		t.Fatal(err)
	}
	keyHash, requestHash := sha256.Sum256(keyBytes), sha256.Sum256([]byte("previous checkout"))
	if _, err := f.pool.Exec(f.ctx, "INSERT INTO guest_order_attempts (key_hash,request_hash,order_number) VALUES ($1,$2,$3)",
		keyHash[:], requestHash[:], number); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(config.Config{}, f.pool)
	statusPath := fmt.Sprintf("/api/v1/orders/%d/status", number)
	requireGuestOrderJSON[orderStatus](t, guestOrderRequest(handler, http.MethodGet, statusPath, nil, "", token), http.StatusOK)
	reportBase := "/api/v1/admin/orders/report"
	searchPath := reportBase + "?q=" + url.QueryEscape("+79991112233")
	before := catalogJSON[shiftReport](t, f.admin.json(http.MethodGet, searchPath, nil, http.StatusOK))
	if len(before.Orders) != 1 || before.Orders[0].Phone != "+79991112233" {
		t.Fatalf("contact lookup before erasure: %+v", before.Orders)
	}
	nowEvent := catalogJSON[orderContactRetention](t, f.admin.json(http.MethodPut, path,
		map[string]string{"reason": reason}, http.StatusOK))
	if nowEvent.Status != "paid" || nowEvent.EffectiveAt == nil || nowEvent.EraseBy == nil ||
		nowEvent.EffectiveAt.Before(paid) || nowEvent.EraseBy.Sub(*nowEvent.EffectiveAt) != contactRetentionWindow {
		t.Fatalf("default event time: %+v", nowEvent)
	}
	received := paid.Add(-time.Minute)
	// A withdrawal may occur while the order is still being finished.
	registration := map[string]any{"reason": "consent_withdrawn", "effectiveAt": received}
	scheduled := catalogJSON[orderContactRetention](t, f.admin.json(http.MethodPut, path, registration, http.StatusOK))
	if scheduled.EffectiveAt == nil || !scheduled.EffectiveAt.Equal(received.Truncate(time.Microsecond)) {
		t.Fatalf("withdrawal time: %+v", scheduled)
	}
	f.admin.json(http.MethodPut, path, registration, http.StatusOK)
	f.admin.json(http.MethodPut, path, map[string]string{"reason": reason}, http.StatusConflict)
	first := catalogJSON[orderContactRetention](t, f.admin.json(http.MethodPost, path+"/erase", nil, http.StatusOK))
	second := catalogJSON[orderContactRetention](t, f.admin.json(http.MethodPost, path+"/erase", nil, http.StatusOK))
	if first.ErasedAt == nil || second.ErasedAt == nil || !first.ErasedAt.Equal(*second.ErasedAt) {
		t.Fatalf("manual erasure or replay: %+v, %+v", first, second)
	}
	f.admin.json(http.MethodDelete, path, nil, http.StatusConflict)
	f.admin.json(http.MethodPut, path, map[string]string{"reason": reason}, http.StatusConflict)
	requireGuestOrderJSON[catalogError](t, guestOrderRequest(handler, http.MethodGet, statusPath, nil, "", token), http.StatusNotFound)
	requireGuestOrderJSON[catalogError](t, guestOrderRequest(handler, http.MethodPost, "/api/v1/orders",
		[]byte("{}"), key, token), http.StatusConflict)

	after := catalogJSON[shiftReport](t, f.admin.json(http.MethodGet, searchPath, nil, http.StatusOK))
	if len(after.Orders) != 0 {
		t.Fatal("erased phone still matches search")
	}
	byNumber := catalogJSON[shiftReport](t, f.admin.json(http.MethodGet,
		reportBase+"?q="+url.QueryEscape(fmt.Sprintf("№%d", number)), nil, http.StatusOK))
	if len(byNumber.Orders) != 1 || byNumber.Orders[0].Name != "" || byNumber.Orders[0].Phone != "" || byNumber.Orders[0].Address != nil ||
		byNumber.Summary.RevenueKopecks != before.Summary.RevenueKopecks || byNumber.Summary.OrderedKopecks != before.Summary.OrderedKopecks {
		t.Fatalf("retained order/accounting data: %+v", byNumber)
	}
	var contactsCleared bool
	if err := f.pool.QueryRow(f.ctx, `
		SELECT customer_name = '' AND phone = '' AND address IS NULL AND status_token_hash IS NULL AND request_hash IS NULL
		FROM guest_orders JOIN guest_order_attempts ON order_number=number WHERE number=$1`, number).Scan(&contactsCleared); err != nil || !contactsCleared {
		t.Fatalf("stored contacts or credentials remain: %v, %v", !contactsCleared, err)
	}
	var auditCount, erasureCount int
	if err := f.pool.QueryRow(f.ctx, `
		SELECT count(*), count(*) FILTER (WHERE action='contact_erased_manual' AND actor='owner' AND removed_name AND removed_address AND created_at=$2)
		FROM guest_order_contact_audit WHERE order_number=$1`, number, *first.ErasedAt).Scan(&auditCount, &erasureCount); err != nil ||
		auditCount != 3 || erasureCount != 1 {
		t.Fatalf("manual audit rows: %d / %d (%v)", auditCount, erasureCount, err)
	}
}

func TestOrderContactRetentionWorker(t *testing.T) {
	f := newOperationsFixture(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	created, paid := now.Add(-40*24*time.Hour), now.Add(-35*24*time.Hour)
	active, _ := f.seed("", "accepted", 90000, 0, created, nil)
	unregistered, _ := f.seed("", "paid", 90000, 0, created, &paid)
	cleared, _ := f.seed("", "paid", 90000, 0, created, &paid)
	due, _ := f.seed("", "paid", 90000, 0, created, &paid)
	if _, err := f.pool.Exec(f.ctx, "UPDATE guest_orders SET customer_name='' WHERE number=$1", due); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"reason": "purpose_ended", "effectiveAt": paid}
	f.admin.json(http.MethodPut, retentionPath(active), input, http.StatusConflict)
	f.admin.json(http.MethodPut, retentionPath(cleared), input, http.StatusOK)
	f.admin.json(http.MethodDelete, retentionPath(cleared), nil, http.StatusOK)
	scheduled := catalogJSON[orderContactRetention](t, f.admin.json(http.MethodPut, retentionPath(due), input, http.StatusOK))
	if scheduled.EraseBy == nil || !scheduled.EraseBy.Equal(paid.Add(contactRetentionWindow)) {
		t.Fatalf("worker deadline: %+v", scheduled)
	}
	api := orderAPI{db: f.pool}
	if erased, err := api.eraseNextDueContacts(f.ctx, scheduled.EraseBy.Add(-time.Microsecond)); err != nil || erased {
		t.Fatalf("contacts erased before the deadline: %v, %v", erased, err)
	}
	type result struct {
		erased bool
		err    error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			erased, err := api.eraseNextDueContacts(f.ctx, *scheduled.EraseBy)
			results <- result{erased, err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.erased == second.erased {
		t.Fatalf("overlapping workers: %+v, %+v", first, second)
	}
	for _, untouched := range []int64{active, unregistered, cleared} {
		value := catalogJSON[orderContactRetention](t, f.admin.json(http.MethodGet, retentionPath(untouched), nil, http.StatusOK))
		if value.Reason != nil || value.ErasedAt != nil {
			t.Fatalf("unregistered or cleared order %d: %+v", untouched, value)
		}
	}
	var auditCount int
	if err := f.pool.QueryRow(f.ctx, `
		SELECT count(*) FROM guest_order_contact_audit WHERE order_number=$1 AND action='contact_erased_automatic'
		AND erase_by=$2 AND NOT removed_name AND NOT removed_address`, due, *scheduled.EraseBy).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("automatic audit rows: %d (%v)", auditCount, err)
	}
	var clearedAudit int
	if err := f.pool.QueryRow(f.ctx, `
		SELECT count(*) FROM guest_order_contact_audit WHERE order_number=$1 AND action='contact_schedule_cleared' AND actor='owner'`,
		cleared).Scan(&clearedAudit); err != nil || clearedAudit != 1 {
		t.Fatalf("cleared schedule audit rows: %d (%v)", clearedAudit, err)
	}
}
