package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"torotoro/internal/adminauth"
	"torotoro/internal/config"
	"torotoro/migrations"
)

func TestRestaurantCatalogWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := openCatalogTestDatabase(t, ctx)
	const password = "catalog test password"
	passwordHash, err := adminauth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO admin_accounts (username, password_hash) VALUES ('owner', $1)", passwordHash); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewTLSServer(NewHandler(config.Config{MediaDir: t.TempDir()}, pool))
	t.Cleanup(server.Close)
	guestHTTP := *server.Client()
	guestHTTP.Timeout = 10 * time.Second
	guest := catalogTestClient{t: t, baseURL: server.URL, client: &guestHTTP}
	const adminURL = "/api/v1/admin"
	const menuURL = "/api/v1/menu"
	categoryData := map[string]any{"name": "Тестовая категория", "sortOrder": 0, "published": true}
	guest.json(http.MethodPost, adminURL+"/categories", categoryData, http.StatusUnauthorized)
	guest.json(http.MethodGet, adminURL+"/catalog", nil, http.StatusUnauthorized)
	guest.json(http.MethodPost, adminURL+"/session", map[string]string{"login": "owner", "password": "wrong"}, http.StatusUnauthorized)

	admin, originalCookie := signInForCatalogTest(t, guest, password)
	session := catalogJSON[sessionResponse](t, admin.json(http.MethodGet, adminURL+"/session", nil, http.StatusOK))
	if session.CSRFToken != admin.csrf {
		t.Fatal("restoring the session did not return its CSRF token")
	}
	noCSRF := admin
	noCSRF.csrf = "invalid token"
	noCSRF.json(http.MethodPost, adminURL+"/categories", categoryData, http.StatusForbidden)
	group := catalogJSON[category](t, admin.json(http.MethodPost, adminURL+"/categories", categoryData, http.StatusCreated))
	if group.ID == "" || !group.Published {
		t.Fatalf("expected a published category, got %+v", group)
	}

	const dishName = "Тестовое блюдо"
	dishData := map[string]any{
		"categoryId": group.ID, "name": dishName, "composition": "Рис и овощи", "weightGrams": 300,
		"allergens": []string{}, "tags": []string{"тест"}, "priceKopecks": 12500, "sortOrder": 0,
		"published": false, "available": true,
	}
	saved := catalogJSON[dish](t, admin.json(http.MethodPost, adminURL+"/dishes", dishData, http.StatusCreated))
	const dishesPath = adminURL + "/dishes/"
	dishURL := dishesPath + saved.ID
	photosURL := dishURL + "/photos"
	draftMenu := catalogJSON[menu](t, guest.json(http.MethodGet, menuURL, nil, http.StatusOK))
	if len(draftMenu.Dishes) != 0 {
		t.Fatalf("public menu contains draft dishes: %+v", draftMenu.Dishes)
	}

	guest.json(http.MethodPost, photosURL, nil, http.StatusUnauthorized)
	invalidForm, invalidContentType := catalogPhotoForm(t, []byte("not an image"))
	invalidImage := catalogJSON[catalogError](t, admin.exchange(http.MethodPost, photosURL, invalidContentType, invalidForm, http.StatusBadRequest))
	if invalidImage.Field != "photo" {
		t.Fatalf("invalid image error field = %q, want photo", invalidImage.Field)
	}
	var original bytes.Buffer
	if err := png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 640, 320))); err != nil {
		t.Fatal(err)
	}
	form, contentType := catalogPhotoForm(t, original.Bytes())
	uploaded := catalogJSON[photo](t, admin.exchange(http.MethodPost, photosURL, contentType, form, http.StatusCreated))
	originalResponse := guest.json(http.MethodGet, uploaded.URL, nil, http.StatusOK)
	if !bytes.Equal(originalResponse.body, original.Bytes()) {
		t.Fatal("served original differs from the uploaded file")
	}
	thumbResponse := guest.json(http.MethodGet, uploaded.ThumbnailURL, nil, http.StatusOK)
	info, format, err := image.DecodeConfig(bytes.NewReader(thumbResponse.body))
	if err != nil || format != "jpeg" || info.Width != 480 || info.Height != 240 {
		t.Fatalf("thumbnail is %v (%s), want a 480×240 JPEG: %v", info, format, err)
	}

	dishData["published"] = true
	admin.json(http.MethodPut, dishURL, dishData, http.StatusOK)
	publicMenu := catalogJSON[menu](t, guest.json(http.MethodGet, menuURL, nil, http.StatusOK))
	if len(publicMenu.Categories) != 1 || publicMenu.Categories[0] != group {
		t.Fatalf("published category missing from public menu: %+v", publicMenu.Categories)
	}
	publicDish := requirePublicDish(t, guest, saved.ID, 12500, true)
	if publicDish.Name != dishName || len(publicDish.Photos) != 1 || publicDish.Photos[0] != uploaded {
		t.Fatalf("published dish does not contain its name and photo: %+v", publicDish)
	}

	dishData["priceKopecks"] = -1
	invalidPrice := catalogJSON[catalogError](t, admin.json(http.MethodPut, dishURL, dishData, http.StatusBadRequest))
	if invalidPrice.Field != "priceKopecks" {
		t.Fatalf("negative price error field = %q, want priceKopecks", invalidPrice.Field)
	}
	requirePublicDish(t, guest, saved.ID, 12500, true)
	secondAdmin, _ := signInForCatalogTest(t, guest, password)
	dishData["priceKopecks"] = 15950
	secondAdmin.json(http.MethodPut, dishURL, dishData, http.StatusOK)
	requirePublicDish(t, guest, saved.ID, 15950, true)

	secondAdmin.json(http.MethodPatch, dishesPath+"availability", map[string]any{"dishIds": []string{saved.ID}, "available": false}, http.StatusNoContent)
	requirePublicDish(t, guest, saved.ID, 15950, false)
	admin.json(http.MethodDelete, adminURL+"/session", nil, http.StatusNoContent)
	admin.json(http.MethodGet, adminURL+"/session", nil, http.StatusUnauthorized)
	// Explicitly send the old cookie again after the browser jar clears it.
	replay := guest
	replay.csrf, replay.cookie = admin.csrf, originalCookie
	dishData["priceKopecks"] = 20000
	replay.json(http.MethodPut, dishURL, dishData, http.StatusUnauthorized)
	requirePublicDish(t, guest, saved.ID, 15950, false)

	secondAdmin.json(http.MethodDelete, photosURL+"/"+uploaded.ID, nil, http.StatusNoContent)
	guest.json(http.MethodGet, uploaded.URL, nil, http.StatusNotFound)
	afterDeletion := requirePublicDish(t, guest, saved.ID, 15950, false)
	if len(afterDeletion.Photos) != 0 {
		t.Fatalf("deleted photo still visible: %+v", afterDeletion.Photos)
	}
	var beforePrice, afterPrice int64
	if err := pool.QueryRow(ctx, `
		SELECT (before_state->>'priceKopecks')::bigint, (after_state->>'priceKopecks')::bigint
		FROM menu_audit WHERE entity_id = $1 AND action = 'update' AND admin_id IS NOT NULL
		ORDER BY id DESC LIMIT 1`, saved.ID).Scan(&beforePrice, &afterPrice); err != nil {
		t.Fatal(err)
	}
	if beforePrice != 12500 || afterPrice != 15950 {
		t.Fatalf("audited price changed from %d to %d, want 12500 to 15950", beforePrice, afterPrice)
	}
	dishData["priceKopecks"] = 15950
	dishData["discountPriceKopecks"] = 10500
	secondAdmin.json(http.MethodPut, dishURL, dishData, http.StatusOK)
	requirePublicDish(t, guest, saved.ID, 10500, true)
	delete(dishData, "discountPriceKopecks")
	secondAdmin.json(http.MethodPut, dishURL, dishData, http.StatusOK)
	requirePublicDish(t, guest, saved.ID, 10500, true)
	dishData["discountPriceKopecks"] = nil
	secondAdmin.json(http.MethodPut, dishURL, dishData, http.StatusOK)
	requirePublicDish(t, guest, saved.ID, 15950, true)
	if _, err := pool.Exec(ctx, "UPDATE admin_login_attempts SET attempts = 8 WHERE key LIKE 'login:%'"); err != nil {
		t.Fatal(err)
	}
	limited := guest.json(http.MethodPost, adminURL+"/session", map[string]string{"login": "owner", "password": password}, http.StatusTooManyRequests)
	if limited.header.Get("Retry-After") == "" {
		t.Fatal("rate-limited sign-in did not advertise when to retry")
	}
}

func openCatalogTestDatabase(t *testing.T, ctx context.Context) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the restaurant catalog integration test")
	}
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := pgx.Identifier{"catalog_test_" + rand.Text()}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("remove test schema: %v", err)
		}
	})
	settings, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	settings.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	connection, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	if err := migrations.Apply(ctx, connection.Conn()); err != nil {
		t.Fatal(err)
	}
	return pool
}

func signInForCatalogTest(t *testing.T, guest catalogTestClient, password string) (catalogTestClient, *http.Cookie) {
	t.Helper()
	admin := guest
	client := *guest.client
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client.Jar = jar
	admin.client = &client
	result := admin.json(http.MethodPost, "/api/v1/admin/session", map[string]string{"login": "owner", "password": password}, http.StatusOK)
	admin.csrf = catalogJSON[sessionResponse](t, result).CSRFToken
	if len(result.cookies) != 1 {
		t.Fatalf("sign-in returned %d cookies, want 1", len(result.cookies))
	}
	cookie := result.cookies[0]
	if admin.csrf == "" || cookie.Name != "__Host-torotoro-admin" || cookie.Value == "" || !cookie.Secure ||
		!cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Fatal("sign-in did not issue a CSRF token and a secure host-only session cookie")
	}
	return admin, cookie
}

func requirePublicDish(t *testing.T, guest catalogTestClient, id string, price int64, available bool) dish {
	t.Helper()
	public := catalogJSON[menu](t, guest.json(http.MethodGet, "/api/v1/menu", nil, http.StatusOK))
	if len(public.Dishes) != 1 {
		t.Fatalf("public menu contains %d dishes, want 1", len(public.Dishes))
	}
	got := public.Dishes[0]
	if got.ID != id || got.PriceKopecks != price || got.Available != available {
		t.Fatalf("public dish id=%s price=%d available=%t, want id=%s price=%d available=%t", got.ID, got.PriceKopecks, got.Available, id, price, available)
	}
	return got
}

func catalogPhotoForm(t *testing.T, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	form := new(bytes.Buffer)
	writer := multipart.NewWriter(form)
	part, err := writer.CreateFormFile("photo", "dish.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return form, writer.FormDataContentType()
}

type catalogTestClient struct {
	t       *testing.T
	baseURL string
	client  *http.Client
	csrf    string
	cookie  *http.Cookie
}

type catalogTestResponse struct {
	body    []byte
	cookies []*http.Cookie
	header  http.Header
}

func (client catalogTestClient) json(method, path string, payload any, status int) catalogTestResponse {
	client.t.Helper()
	var body io.Reader
	contentType := ""
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			client.t.Fatal(err)
		}
		body, contentType = bytes.NewReader(data), "application/json"
	}
	return client.exchange(method, path, contentType, body, status)
}

func (client catalogTestClient) exchange(method, path, contentType string, body io.Reader, status int) catalogTestResponse {
	client.t.Helper()
	request, err := http.NewRequest(method, client.baseURL+path, body)
	if err != nil {
		client.t.Fatal(err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if client.csrf != "" {
		request.Header.Set("X-CSRF-Token", client.csrf)
	}
	if client.cookie != nil {
		request.AddCookie(client.cookie)
	}
	response, err := client.client.Do(request)
	if err != nil {
		client.t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		client.t.Fatal(err)
	}
	if response.StatusCode != status {
		client.t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.StatusCode, status, data)
	}
	return catalogTestResponse{body: data, cookies: response.Cookies(), header: response.Header}
}

func catalogJSON[T any](t *testing.T, result catalogTestResponse) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(result.body, &value); err != nil {
		t.Fatalf("decode catalog response: %v", err)
	}
	return value
}
