package app

import (
	"net/http"
	"testing"
	"time"

	"torotoro/internal/config"
)

func TestStorefrontContentAndPartnerBanner(t *testing.T) {
	f := newOperationsFixture(t)
	const publicPath = "/api/v1/storefront"
	const adminPath = "/api/v1/admin/storefront"
	const bannerPath = adminPath + "/banners"
	readPublic := func() storefront {
		t.Helper()
		return catalogJSON[storefront](t, f.guest.json(http.MethodGet, publicPath, nil, http.StatusOK))
	}
	initial := readPublic()
	if initial.Message != "" || initial.Delivery != "" || initial.Banners == nil || len(initial.Banners) != 0 {
		t.Fatalf("initial storefront: %+v", initial)
	}
	f.guest.json(http.MethodGet, adminPath, nil, http.StatusUnauthorized)
	content := storefrontContent{Message: "Информация", Delivery: "Первая строка\nВторая строка", Contacts: "Северск"}
	withoutCSRF := f.admin
	withoutCSRF.csrf = ""
	withoutCSRF.json(http.MethodPut, adminPath, content, http.StatusForbidden)
	f.admin.json(http.MethodPut, adminPath, content, http.StatusOK)
	if actual := readPublic(); actual.Message != content.Message || actual.Delivery != content.Delivery {
		t.Fatalf("public content: %+v", actual)
	}

	const destination = "https://partner.example/offer?from=torotoro"
	input := map[string]any{"title": "Партнёр", "imageUrl": "/media/partner.png", "linkUrl": "javascript:alert(1)", "enabled": true}
	f.admin.json(http.MethodPost, bannerPath, input, http.StatusBadRequest)
	input["linkUrl"] = destination
	input["startsAt"] = time.Now().Add(time.Hour)
	future := catalogJSON[partnerBanner](t, f.admin.json(http.MethodPost, bannerPath, input, http.StatusCreated))
	delete(input, "startsAt")
	active := catalogJSON[partnerBanner](t, f.admin.json(http.MethodPost, bannerPath, input, http.StatusCreated))
	if visible := readPublic().Banners; len(visible) != 1 || visible[0].ID != active.ID || visible[0].LinkURL != destination {
		t.Fatalf("visible banners: %+v", visible)
	}
	activePath := publicPath + "/banners/" + active.ID
	futurePath := publicPath + "/banners/" + future.ID
	f.guest.json(http.MethodPost, futurePath+"/impression", nil, http.StatusNotFound)
	f.guest.json(http.MethodPost, activePath+"/impression", nil, http.StatusNoContent)
	f.guest.json(http.MethodPost, activePath+"/impression", nil, http.StatusNoContent)

	client := *f.guest.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	clicker := f.guest
	clicker.client = &client
	click := clicker.json(http.MethodGet, activePath+"/click", nil, http.StatusFound)
	if click.header.Get("Location") != destination {
		t.Fatalf("click destination: %q", click.header.Get("Location"))
	}
	clicker.json(http.MethodGet, futurePath+"/click", nil, http.StatusNotFound)

	configured := catalogJSON[struct{ Banners []partnerBanner }](t, f.admin.json(http.MethodGet, bannerPath, nil, http.StatusOK))
	if len(configured.Banners) != 2 {
		t.Fatalf("configured banners: %+v", configured.Banners)
	}
	for _, banner := range configured.Banners {
		if banner.ID == active.ID && (banner.Impressions != 2 || banner.Clicks != 1) ||
			banner.ID == future.ID && (banner.Impressions != 0 || banner.Clicks != 0) {
			t.Fatalf("unexpected banner counters: %+v", banner)
		}
	}
	input["endsAt"] = time.Now().Add(-time.Hour)
	f.admin.json(http.MethodPut, bannerPath+"/"+active.ID, input, http.StatusOK)
	f.guest.json(http.MethodPost, activePath+"/impression", nil, http.StatusNotFound)
	clicker.json(http.MethodGet, activePath+"/click", nil, http.StatusNotFound)
	f.admin.json(http.MethodDelete, bannerPath+"/"+active.ID, nil, http.StatusNoContent)
	content.Message = ""
	f.admin.json(http.MethodPut, adminPath, content, http.StatusOK)
	final := readPublic()
	if final.Message != "" || len(final.Banners) != 0 {
		t.Fatalf("unpublished storefront: %+v", final)
	}
}

func TestStorefrontPromotionRequotesAtExpiry(t *testing.T) {
	f := newOperationsFixture(t)
	openTestSchedule(t, f.ctx, f.pool)
	var itemID string
	if err := f.pool.QueryRow(f.ctx, `
		WITH category AS (INSERT INTO menu_categories(name,published) VALUES('Меню',true) RETURNING id)
		INSERT INTO menu_items(category_id,name,price_kopecks,discount_price_kopecks,published)
		SELECT id,'Ролл',120000,110000,true FROM category RETURNING id::text`).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	const promotionsPath = "/api/v1/admin/storefront/promotions"
	path := promotionsPath + "/" + itemID
	type promotionInput struct {
		PriceKopecks int64     `json:"priceKopecks"`
		StartsAt     time.Time `json:"startsAt"`
		EndsAt       time.Time `json:"endsAt"`
	}
	now := time.Now()
	input := promotionInput{StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), PriceKopecks: 90000}
	f.guest.json(http.MethodPut, path, input, http.StatusUnauthorized)
	f.admin.json(http.MethodPut, path, input, http.StatusOK)
	handler := NewHandler(config.Config{}, f.pool)
	request := orderQuoteRequest{Fulfillment: "delivery", Address: "Центральный КПП", Items: []orderItemRequest{{DishID: itemID, Quantity: 1}}}
	readQuote := func(wantPrice, wantFee int64) orderQuote {
		t.Helper()
		publicMenu := catalogJSON[menu](t, f.guest.json(http.MethodGet, "/api/v1/menu", nil, http.StatusOK))
		if len(publicMenu.Dishes) != 1 || publicMenu.Dishes[0].PriceKopecks != wantPrice {
			t.Fatalf("public promotion price: %+v", publicMenu.Dishes)
		}
		shown := publicMenu.Dishes[0]
		if wantPrice < 120000 && (shown.OriginalPriceKopecks == nil || *shown.OriginalPriceKopecks != 120000 ||
			shown.DiscountPriceKopecks == nil || *shown.DiscountPriceKopecks != wantPrice) {
			t.Fatalf("original price missing from discounted dish: %+v", shown)
		}
		if wantPrice == 120000 && shown.OriginalPriceKopecks != nil {
			t.Fatalf("undiscounted dish includes an original price: %+v", shown)
		}
		quote := requireGuestOrderJSON[orderQuote](t, guestOrderRequest(handler, http.MethodPost, "/api/v1/orders/quote",
			guestOrderJSON(t, request), "", ""), http.StatusOK)
		if quote.SubtotalKopecks != wantPrice || quote.DeliveryKopecks != wantFee {
			t.Fatalf("quoted promotion price: %+v", quote)
		}
		return quote
	}
	readQuote(110000, 0)
	input.StartsAt = now.Add(-time.Hour)
	f.admin.json(http.MethodPut, path, input, http.StatusOK)
	promoted := readQuote(90000, 20000)
	adminCatalog := catalogJSON[menu](t, f.admin.json(http.MethodGet, "/api/v1/admin/catalog", nil, http.StatusOK))
	if len(adminCatalog.Dishes) != 1 || adminCatalog.Dishes[0].PriceKopecks != 120000 || adminCatalog.Dishes[0].OriginalPriceKopecks != nil {
		t.Fatalf("admin catalog price changed: %+v", adminCatalog.Dishes)
	}
	if _, err := f.pool.Exec(f.ctx, "UPDATE menu_items SET promotion_ends_at=statement_timestamp() WHERE id=$1", itemID); err != nil {
		t.Fatal(err)
	}
	expired := readQuote(110000, 0)
	order := orderCreateRequest{orderQuoteRequest: request, Address: request.Address, QuoteVersion: promoted.Version,
		Name: "Гость", Phone: "+79991112233", Consent: true, PaymentMethod: "cash"}
	response := guestOrderRequest(handler, http.MethodPost, "/api/v1/orders", guestOrderJSON(t, order), randomToken(), randomToken())
	replacement := requireGuestOrderJSON[struct{ Quote orderQuote }](t, response, http.StatusConflict).Quote
	if replacement.Version != expired.Version || replacement.SubtotalKopecks != 110000 || replacement.DeliveryKopecks != 0 {
		t.Fatalf("changed quote: %+v", replacement)
	}
	order.QuoteVersion = replacement.Version
	response = guestOrderRequest(handler, http.MethodPost, "/api/v1/orders", guestOrderJSON(t, order), randomToken(), randomToken())
	saved := requireGuestOrderJSON[orderStatus](t, response, http.StatusCreated)
	if saved.TotalKopecks != 110000 || saved.DeliveryKopecks != 0 {
		t.Fatalf("stored total: %+v", saved)
	}
	f.admin.json(http.MethodDelete, path, nil, http.StatusNoContent)
	if _, err := f.pool.Exec(f.ctx, "UPDATE menu_items SET discount_price_kopecks=price_kopecks WHERE id=$1", itemID); err != nil {
		t.Fatal(err)
	}
	readQuote(120000, 0)
	var changes int
	if err := f.pool.QueryRow(f.ctx, `
		SELECT count(*) FROM menu_audit WHERE entity_type='storefront_promotion' AND entity_id=$1 AND admin_id IS NOT NULL`, itemID).
		Scan(&changes); err != nil || changes != 3 {
		t.Fatalf("promotion audit records %d (%v)", changes, err)
	}
}
