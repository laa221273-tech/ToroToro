package app

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"slices"
	"testing"

	"torotoro/internal/config"
)

func TestMenuDeletionWithPostgres(t *testing.T) {
	f := newOperationsFixture(t)
	openTestSchedule(t, f.ctx, f.pool)
	const categories = "/api/v1/admin/categories"
	const dishes = "/api/v1/admin/dishes"
	group := catalogJSON[category](t, f.admin.json(http.MethodPost, categories, map[string]any{
		"name": "Закуски", "published": true, "sortOrder": 0,
	}, http.StatusCreated))
	fields := dishFields{
		CategoryID: group.ID, Name: "Ролл", Composition: "Рис, рыба",
		PriceKopecks: 12500, Available: true, Tags: []string{}, Allergens: []string{},
	}
	item := catalogJSON[dish](t, f.admin.json(http.MethodPost, dishes, fields, http.StatusCreated))
	groupURL, dishURL := categories+"/"+group.ID, dishes+"/"+item.ID
	noCSRF := f.admin
	noCSRF.csrf = ""
	for _, url := range []string{groupURL, dishURL} {
		f.guest.json(http.MethodDelete, url, nil, http.StatusUnauthorized)
		noCSRF.json(http.MethodDelete, url, nil, http.StatusForbidden)
		f.admin.json(http.MethodDelete, url+"-invalid", nil, http.StatusBadRequest)
	}
	// A draft dish must also prevent category deletion.
	conflict := catalogJSON[map[string]string](t, f.admin.json(http.MethodDelete, groupURL, nil, http.StatusConflict))
	if conflict["code"] != "category_not_empty" || conflict["message"] == "" {
		t.Fatalf("unexpected nonempty-category error: %v", conflict)
	}
	fields.Published = true
	f.admin.json(http.MethodPut, dishURL, fields, http.StatusOK)
	var original bytes.Buffer
	if err := png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	var photos []photo
	for range 2 {
		form, contentType := catalogPhotoForm(t, original.Bytes())
		uploaded := catalogJSON[photo](t, f.admin.exchange(http.MethodPost, dishURL+"/photos", contentType, form, http.StatusCreated))
		photos = append(photos, uploaded)
		f.guest.json(http.MethodGet, uploaded.URL, nil, http.StatusOK)
		f.guest.json(http.MethodGet, uploaded.ThumbnailURL, nil, http.StatusOK)
	}
	selection := orderQuoteRequest{Fulfillment: "pickup", Items: []orderItemRequest{{DishID: item.ID, Quantity: 2}}}
	quote := func() orderQuote {
		t.Helper()
		return catalogJSON[orderQuote](t, f.guest.json(http.MethodPost, "/api/v1/orders/quote", selection, http.StatusOK))
	}
	input := orderCreateRequest{
		orderQuoteRequest: selection, QuoteVersion: quote().Version, Phone: "+79991112233", PaymentMethod: "cash",
	}
	created := requireGuestOrderJSON[orderStatus](t, guestOrderRequest(NewHandler(config.Config{}, f.pool),
		http.MethodPost, "/api/v1/orders", guestOrderJSON(t, input), randomToken(), randomToken()), http.StatusCreated)

	f.admin.json(http.MethodDelete, dishURL, nil, http.StatusNoContent)
	f.admin.json(http.MethodDelete, dishURL, nil, http.StatusNotFound)
	for _, p := range photos {
		f.guest.json(http.MethodGet, p.URL, nil, http.StatusNotFound)
		f.guest.json(http.MethodGet, p.ThumbnailURL, nil, http.StatusNotFound)
	}
	if got := quote(); !slices.Equal(got.UnavailableDishIDs, []string{item.ID}) {
		t.Fatalf("deleted dish did not become unavailable: %+v", got)
	}
	f.admin.json(http.MethodDelete, groupURL, nil, http.StatusNoContent)
	f.admin.json(http.MethodDelete, groupURL, nil, http.StatusNotFound)
	for _, result := range []catalogTestResponse{
		f.admin.json(http.MethodGet, "/api/v1/admin/catalog", nil, http.StatusOK),
		f.guest.json(http.MethodGet, "/api/v1/menu", nil, http.StatusOK),
	} {
		if got := catalogJSON[menu](t, result); len(got.Categories) != 0 || len(got.Dishes) != 0 {
			t.Fatalf("deleted entries still in menu: %+v", got)
		}
	}
	var savedName string
	var savedQuantity int
	var savedPrice int64
	if err := f.pool.QueryRow(f.ctx, `SELECT name, quantity, unit_price_kopecks FROM guest_order_items
		WHERE order_number = $1 AND dish_id = $2`, created.Number, item.ID).Scan(&savedName, &savedQuantity, &savedPrice); err != nil {
		t.Fatal(err)
	}
	if savedName != fields.Name || savedQuantity != 2 || savedPrice != fields.PriceKopecks {
		t.Fatalf("order snapshot changed: %q, %d × %d", savedName, savedQuantity, savedPrice)
	}
	var count int
	var deletedDish dish
	var deletedGroup category
	var shiftDates []string
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*),
		array_agg(DISTINCT to_char(created_at AT TIME ZONE 'Asia/Tomsk', 'YYYY-MM-DD')),
		(jsonb_agg(before_state) FILTER (WHERE entity_type = 'dish' AND entity_id = $1))->0,
		(jsonb_agg(before_state) FILTER (WHERE entity_type = 'category' AND entity_id = $2))->0
		FROM menu_audit WHERE action = 'delete' AND admin_id IS NOT NULL AND after_state IS NULL`, item.ID, group.ID).
		Scan(&count, &shiftDates, &deletedDish, &deletedGroup); err != nil {
		t.Fatal(err)
	}
	if count != 2 || deletedGroup != group || deletedDish.Name != fields.Name || !slices.Equal(deletedDish.Photos, photos) {
		t.Fatalf("unexpected deletion audit: %d entries, category %+v, dish %+v", count, deletedGroup, deletedDish)
	}
	want := map[string]string{"dish_delete": fields.Name, "category_delete": group.Name}
	for _, date := range shiftDates {
		audit := catalogJSON[struct{ Entries []shiftAuditEntry }](t, f.admin.json(http.MethodGet,
			"/api/v1/admin/orders/audit?date="+date, nil, http.StatusOK))
		for _, entry := range audit.Entries {
			if entry.Actor == "owner" && entry.Detail == want[entry.Action] {
				delete(want, entry.Action)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing deletions in the shift audit: %v", want)
	}
}
