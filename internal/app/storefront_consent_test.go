package app

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"torotoro/internal/config"
)

func TestStorefrontOrdersWithoutConsent(t *testing.T) {
	f := newOperationsFixture(t)
	openTestSchedule(t, f.ctx, f.pool)
	const archivedText = "Прежний текст согласия"
	if _, err := f.pool.Exec(f.ctx, "UPDATE storefront_content SET consent=$1 WHERE singleton", archivedText); err != nil {
		t.Fatal(err)
	}
	const adminPath = "/api/v1/admin/storefront"
	f.admin.json(http.MethodPut, adminPath, map[string]string{
		"message": "", "delivery": "", "privacy": "Политика", "terms": "Условия",
		"consent": "Текст из устаревшей панели",
	}, http.StatusOK)
	for _, data := range []map[string]any{
		catalogJSON[map[string]any](t, f.guest.json(http.MethodGet, "/api/v1/storefront", nil, http.StatusOK)),
		catalogJSON[map[string]any](t, f.admin.json(http.MethodGet, adminPath, nil, http.StatusOK)),
	} {
		_, hasConsent := data["consent"]
		_, hasVersion := data["consentVersion"]
		if hasConsent || hasVersion || data["privacy"] != "Политика" || data["terms"] != "Условия" {
			t.Fatalf("unexpected storefront documents: %+v", data)
		}
	}
	var storedText string
	if err := f.pool.QueryRow(f.ctx, "SELECT consent FROM storefront_content WHERE singleton").Scan(&storedText); err != nil || storedText != archivedText {
		t.Fatalf("archived text = %q (%v)", storedText, err)
	}

	var itemID string
	if err := f.pool.QueryRow(f.ctx, `
		WITH category AS (INSERT INTO menu_categories(name,published) VALUES('Меню',true) RETURNING id)
		INSERT INTO menu_items(category_id,name,price_kopecks,published)
		SELECT id,'Ролл',90000,true FROM category RETURNING id::text`).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(config.Config{}, f.pool)
	selection := orderQuoteRequest{Fulfillment: "pickup", Items: []orderItemRequest{{DishID: itemID, Quantity: 1}}}
	quote := requireGuestOrderJSON[orderQuote](t, guestOrderRequest(handler, http.MethodPost, "/api/v1/orders/quote",
		guestOrderJSON(t, selection), "", ""), http.StatusOK)
	create := func(payload []byte, key, token string) *httptest.ResponseRecorder {
		t.Helper()
		return guestOrderRequest(handler, http.MethodPost, "/api/v1/orders", payload, key, token)
	}
	current := map[string]any{
		"fulfillment": selection.Fulfillment, "items": selection.Items, "quoteVersion": quote.Version,
		"phone": "+79991112233", "paymentMethod": "cash",
	}
	noConsent := guestOrderJSON(t, current)
	version := sha256.Sum256([]byte(archivedText))
	legacy := orderCreateRequest{orderQuoteRequest: selection, QuoteVersion: quote.Version, Phone: "+79991112233",
		PaymentMethod: "cash", Consent: true, ConsentVersion: hex.EncodeToString(version[:])}
	legacyPayload := guestOrderJSON(t, legacy)
	key, token := randomToken(), randomToken()
	created := requireGuestOrderJSON[orderStatus](t, create(noConsent, key, token), http.StatusCreated)
	if retry := requireGuestOrderJSON[orderStatus](t, create(legacyPayload, key, token), http.StatusOK); retry.Number != created.Number {
		t.Fatal("obsolete consent affected the fingerprint of a new order")
	}
	legacyKey, legacyToken := randomToken(), randomToken()
	oldOrder := requireGuestOrderJSON[orderStatus](t, create(legacyPayload, legacyKey, legacyToken), http.StatusCreated)
	var newlyRecorded int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM guest_orders
		WHERE consent_recorded_at IS NOT NULL OR consent_version IS NOT NULL OR consent_text IS NOT NULL`).Scan(&newlyRecorded); err != nil || newlyRecorded != 0 {
		t.Fatalf("consent recorded for %d new orders (%v)", newlyRecorded, err)
	}

	// Restore the fingerprint and consent snapshot as the previous version stored them.
	legacyHash := sha256.Sum256(legacyPayload)
	if _, err := f.pool.Exec(f.ctx, "UPDATE guest_order_attempts SET request_hash=$1 WHERE order_number=$2", legacyHash[:], oldOrder.Number); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE guest_orders SET consent_recorded_at=created_at, consent_version=$1, consent_text=$2 WHERE number=$3`,
		legacy.ConsentVersion, archivedText, oldOrder.Number); err != nil {
		t.Fatal(err)
	}
	if retry := requireGuestOrderJSON[orderStatus](t, create(legacyPayload, legacyKey, legacyToken), http.StatusOK); retry.Number != oldOrder.Number {
		t.Fatal("legacy retry returned a different order")
	}
	var recordedAt time.Time
	if err := f.pool.QueryRow(f.ctx, "SELECT consent_recorded_at, consent_text FROM guest_orders WHERE number=$1", oldOrder.Number).
		Scan(&recordedAt, &storedText); err != nil || storedText != archivedText || !recordedAt.Equal(oldOrder.CreatedAt) {
		t.Fatalf("legacy consent snapshot changed (%v)", err)
	}
}
