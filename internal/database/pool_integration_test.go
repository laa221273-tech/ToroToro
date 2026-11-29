package database_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"torotoro/internal/app"
	"torotoro/internal/config"
	"torotoro/internal/database"
)

func TestReadinessWithAvailableAndClosedPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}

	handler := app.NewHandler(config.Config{ReadinessDelay: time.Second}, pool)
	assertProbeStatus(t, handler, "/api/v1/health/ready", http.StatusOK)

	pool.Close()
	assertProbeStatus(t, handler, "/api/v1/health/ready", http.StatusServiceUnavailable)
	assertProbeStatus(t, handler, "/api/v1/health/live", http.StatusOK)
}

func assertProbeStatus(t *testing.T, handler http.Handler, path string, want int) {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	if recorder.Code != want {
		t.Fatalf("GET %s status = %d, want %d; body=%s", path, recorder.Code, want, recorder.Body.String())
	}
}
