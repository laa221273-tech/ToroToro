package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"torotoro/internal/config"
)

type probeStub struct {
	err error
}

func (stub probeStub) Ping(context.Context) error {
	return stub.err
}

func TestHealthProbes(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		database readinessChecker
		want     int
		body     string
	}{
		{name: "live without database", path: "/api/v1/health/live", database: probeStub{err: errors.New("down")}, want: http.StatusOK, body: `"status":"ok"`},
		{name: "ready with database", path: "/api/v1/health/ready", database: probeStub{}, want: http.StatusOK, body: `"status":"ok"`},
		{name: "not ready without database", path: "/api/v1/health/ready", database: probeStub{err: errors.New("down")}, want: http.StatusServiceUnavailable, body: `"status":"unavailable"`},
		{name: "not ready without checker", path: "/api/v1/health/ready", database: nil, want: http.StatusServiceUnavailable, body: `"status":"unavailable"`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler := NewHandler(config.Config{ReadinessDelay: time.Second}, test.database)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d", recorder.Code, test.want)
			}
			if !strings.Contains(recorder.Body.String(), test.body) {
				t.Fatalf("body = %q, want it to contain %q", recorder.Body.String(), test.body)
			}
			if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
		})
	}
}

func TestStaticRoutesAndSPAFallback(t *testing.T) {
	root := t.TempDir()
	siteDir := filepath.Join(root, "site")
	adminDir := filepath.Join(root, "admin")
	mediaDir := filepath.Join(root, "media")
	for _, directory := range []string{siteDir, adminDir, mediaDir} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(siteDir, "index.html"), "site index")
	mustWrite(t, filepath.Join(siteDir, "asset.txt"), "site asset")
	mustWrite(t, filepath.Join(adminDir, "index.html"), "admin index")
	mustWrite(t, filepath.Join(mediaDir, "dish.txt"), "media file")

	handler := NewHandler(config.Config{SiteDir: siteDir, AdminDir: adminDir, MediaDir: mediaDir}, probeStub{})
	assertBody(t, handler, "/", http.StatusOK, "site index")
	assertBody(t, handler, "/catalog/favorites", http.StatusOK, "site index")
	assertBody(t, handler, "/asset.txt", http.StatusOK, "site asset")
	assertBody(t, handler, "/admin/sign-in", http.StatusOK, "admin index")
	assertBody(t, handler, "/media/dish.txt", http.StatusOK, "media file")
	assertBody(t, handler, "/media/", http.StatusNotFound, "404 page not found")
	assertBody(t, handler, "/api/v1/unknown", http.StatusNotFound, "404 page not found")
}

func TestAdminRedirect(t *testing.T) {
	handler := NewHandler(config.Config{}, probeStub{})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if recorder.Code != http.StatusPermanentRedirect || recorder.Header().Get("Location") != "/admin/" {
		t.Fatalf("redirect = (%d, %q), want (308, /admin/)", recorder.Code, recorder.Header().Get("Location"))
	}
}

func assertBody(t *testing.T, handler http.Handler, path string, status int, body string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	if recorder.Code != status || !strings.Contains(recorder.Body.String(), body) {
		t.Fatalf("GET %s = (%d, %q), want (%d, body containing %q)", path, recorder.Code, recorder.Body.String(), status, body)
	}
}

func mustWrite(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}
