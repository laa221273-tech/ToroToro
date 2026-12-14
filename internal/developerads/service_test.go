package developerads

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"torotoro/internal/adslot"
)

func TestAdvertisingPanelPublishesAndAuditsOwnBanner(t *testing.T) {
	db := advertisingTestDatabase(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("migration retry: %v", err)
	}
	if err := CreateAccount(ctx, db, "fixture-ts-ad", strings.NewReader("a different fixture password\n")); err != nil {
		t.Fatal(err)
	}
	handler := Handler(db)
	do := func(method, path, body string, cookies []*http.Cookie, csrf string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "https://ads.example"+path, strings.NewReader(body))
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		request.Header.Set("X-CSRF-Token", csrf)
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, request)
		if result.Code != expected {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, result.Code, expected, result.Body)
		}
		return result
	}
	const (
		administration = "/api/v1/admin/banner"
		public         = "/api/v1/banner"
		login          = "/api/v1/admin/session"
		audit          = "/api/v1/admin/audit"
	)
	getPublic := func() adslot.Response {
		t.Helper()
		var result adslot.Response
		decodeResult(t, do(http.MethodGet, public, "", nil, "", http.StatusOK), &result)
		return result
	}

	if banner := getPublic().Banner; banner != nil {
		t.Fatalf("new store has banner %+v", banner)
	}
	do(http.MethodPut, administration, "{}", []*http.Cookie{{Name: "__Host-torotoro-admin", Value: randomToken()}}, "", http.StatusUnauthorized)
	do(http.MethodPost, login, `{"login":"fixture-ts-ad","password":"restaurant fixture password"}`, nil, "", http.StatusUnauthorized)
	response := do(http.MethodPost, login, `{"login":"fixture-ts-ad","password":"a different fixture password"}`, nil, "", http.StatusOK)
	var loggedIn struct {
		CSRFToken string `json:"csrfToken"`
	}
	decodeResult(t, response, &loggedIn)
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName || !cookies[0].HttpOnly ||
		!cookies[0].Secure || cookies[0].Domain != "" || cookies[0].Path != "/" ||
		cookies[0].SameSite != http.SameSiteStrictMode || loggedIn.CSRFToken == "" {
		t.Fatal("expected scoped session cookie and CSRF token")
	}
	do(http.MethodGet, administration, "", cookies, "", http.StatusOK)

	const bannerJSON = `{"title":"Test banner","imageUrl":"https://ads.example/banner.png","linkUrl":"https://ads.example/activity","enabled":true}`
	do(http.MethodPut, administration, bannerJSON, cookies, "", http.StatusForbidden)
	crossSite := httptest.NewRequest(http.MethodPut, "https://ads.example"+administration, strings.NewReader(bannerJSON))
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	crossSite.Header.Set("X-CSRF-Token", loggedIn.CSRFToken)
	crossSite.AddCookie(cookies[0])
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, crossSite)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("cross-site request returned %d, want 403", denied.Code)
	}
	do(http.MethodPut, administration, bannerJSON, cookies, loggedIn.CSRFToken, http.StatusOK)
	if result := getPublic().Banner; result == nil || result.Title != "Test banner" || result.LinkURL != "https://ads.example/activity" {
		t.Fatalf("unexpected published banner %+v", result)
	}
	edit := strings.Replace(bannerJSON, "Test banner", "Updated banner", 1)
	do(http.MethodPut, administration, edit, cookies, loggedIn.CSRFToken, http.StatusOK)
	if current := getPublic().Banner; current == nil || current.Title != "Updated banner" {
		t.Fatalf("updated banner is not visible: %+v", current)
	}
	disable := strings.Replace(edit, "true", "false", 1)
	do(http.MethodPut, administration, disable, cookies, loggedIn.CSRFToken, http.StatusOK)
	if banner := getPublic().Banner; banner != nil {
		t.Fatalf("disabled banner remains visible: %+v", banner)
	}
	do(http.MethodGet, audit, "", nil, "", http.StatusUnauthorized)
	var journal struct {
		Entries []auditEntry `json:"entries"`
	}
	decodeResult(t, do(http.MethodGet, audit, "", cookies, "", http.StatusOK), &journal)
	if len(journal.Entries) != 3 || journal.Entries[0].Action != "disable" ||
		journal.Entries[1].Action != "update" || journal.Entries[2].Action != "create" ||
		journal.Entries[0].Actor != "fixture-ts-ad" || journal.Entries[0].OccurredAt.IsZero() ||
		journal.Entries[0].Previous == nil || !journal.Entries[0].Previous.Enabled || journal.Entries[0].Banner.Enabled {
		t.Fatalf("unexpected audit entries: %+v", journal.Entries)
	}
	do(http.MethodDelete, login, "", cookies, loggedIn.CSRFToken, http.StatusNoContent)
	do(http.MethodGet, administration, "", cookies, "", http.StatusUnauthorized)
}

func decodeResult(t *testing.T, response *httptest.ResponseRecorder, result any) {
	t.Helper()
	if err := json.NewDecoder(response.Body).Decode(result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

func advertisingTestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_TS_AD_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_TS_AD_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	base, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schemaName := "advertising_test_" + strings.ToLower(randomToken()[:16])
	schema := pgx.Identifier{schemaName}.Sanitize()
	if _, err := base.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		_ = base.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := base.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		_ = base.Close(ctx)
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}
