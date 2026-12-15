package app

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"torotoro/internal/config"
)

func TestStorefrontPublishingRoutes(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "index.html"), `<title>ТороТоро — Меню</title>
<meta name="description" content="Меню" /><meta name="robots" content="noindex, nofollow" />`)
	handler := NewHandler(config.Config{SiteDir: root, AdminDir: root, StorefrontPublicOrigin: "https://restaurant.example/"}, nil)
	const noindex = "noindex, nofollow"
	for _, test := range []struct {
		path  string
		body  string
		index string
	}{
		{"/delivery", `<title>ТороТоро — Доставка</title><link rel="canonical" href="https://restaurant.example/delivery"`, ""},
		{"/privacy", `content="Политика конфиденциальности ТороТоро."`, ""},
		{"/checkout", `<title>ТороТоро — Оформление заказа</title>`, noindex},
		{"/order", `<title>ТороТоро — Ваш заказ</title>`, noindex},
		{"/admin/", `<title>ТороТоро — Меню</title>`, noindex},
		{"/robots.txt", "Disallow: /api/\nDisallow: /checkout\nDisallow: /order", ""},
		{"/sitemap.xml", "<loc>https://restaurant.example/terms</loc>", ""},
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), test.body) || recorder.Header().Get("X-Robots-Tag") != test.index {
			t.Errorf("unexpected result for %q: %d %q %q", test.path, recorder.Code, recorder.Header().Get("X-Robots-Tag"), recorder.Body.String())
		}
		if test.path == "/sitemap.xml" {
			for _, excluded := range []string{"/order", "/contacts", "/consent"} {
				if strings.Contains(recorder.Body.String(), "restaurant.example"+excluded) {
					t.Errorf("%s included in the public sitemap: %q", excluded, recorder.Body.String())
				}
			}
		}
	}
	for path, destination := range map[string]string{
		"/contacts": "/terms", "/contacts/": "/terms", "/consent": "/privacy", "/consent/": "/privacy",
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusPermanentRedirect || recorder.Header().Get("Location") != destination {
			t.Errorf("old route %s returned %d and Location %q", path, recorder.Code, recorder.Header().Get("Location"))
		}
	}
	for _, path := range []string{"/api/v1/admin/orders", "/api/v1/orders/123/status"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Header().Get("X-Robots-Tag") != noindex {
			t.Errorf("missing robots exclusion for %q", path)
		}
	}
	unpublished := NewHandler(config.Config{SiteDir: root}, nil)
	assertBody(t, unpublished, "/robots.txt", http.StatusOK, "Disallow: /\n")
	assertBody(t, unpublished, "/delivery", http.StatusOK, `content="noindex, nofollow"`)
}
