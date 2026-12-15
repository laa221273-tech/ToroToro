// Package app wires the HTTP API, web clients and uploaded media into one
// process. Business endpoints are added under the versioned /api/v1 prefix.
package app

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"torotoro/internal/config"
)

type readinessChecker interface {
	Ping(context.Context) error
}

// NewHandler builds the complete HTTP surface for the restaurant container.
func NewHandler(cfg config.Config, database readinessChecker) http.Handler {
	readinessTimeout := cfg.ReadinessDelay
	if readinessTimeout <= 0 {
		readinessTimeout = 2 * time.Second
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health/live", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
	})
	mux.HandleFunc("GET /api/v1/health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		if database == nil || database.Ping(ctx) != nil {
			writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
	})
	if store, ok := database.(catalogDatabase); ok {
		catalog := catalogAPI{db: store, mediaDir: cfg.MediaDir, trustCaddyProxy: cfg.TrustCaddyProxy}
		catalog.register(mux)
		orders := orderAPI{db: store, trustCaddyProxy: cfg.TrustCaddyProxy}
		orders.register(mux, catalog)
	}
	mux.Handle("GET /api/v1/ts-ad", tsAdHandler(cfg.TSAdOrigin))

	// Unknown versioned API routes must remain 404s rather than falling through
	// to a single-page application's index document.
	mux.Handle("/api/", http.NotFoundHandler())

	mux.HandleFunc("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusPermanentRedirect)
	})
	mux.Handle("/admin/", http.StripPrefix("/admin", spaHandler(cfg.AdminDir)))
	mux.Handle("/media/", http.StripPrefix("/media/", fileOnlyHandler(cfg.MediaDir)))
	storefrontSEO{root: cfg.SiteDir, origin: storefrontOrigin(cfg.StorefrontPublicOrigin)}.register(mux)

	return securityHeaders(mux)
}

type healthResponse struct {
	Status string `json:"status"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		if r.URL.Path == "/admin" || strings.HasPrefix(r.URL.Path, "/admin/") ||
			r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		}
		next.ServeHTTP(w, r)
	})
}

func spaHandler(root string) http.Handler {
	files := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		relativePath := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+r.URL.Path)), "/")
		candidate := filepath.Join(root, filepath.FromSlash(relativePath))
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			files.ServeHTTP(w, r)
			return
		}

		indexPath := filepath.Join(root, "index.html")
		if info, err := os.Stat(indexPath); err != nil || info.IsDir() {
			http.Error(w, "web client is not built", http.StatusServiceUnavailable)
			return
		}
		http.ServeFile(w, r, indexPath)
	})
}

func fileOnlyHandler(root string) http.Handler {
	files := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		relativePath := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+r.URL.Path)), "/")
		if relativePath == "" {
			http.NotFound(w, r)
			return
		}
		candidate := filepath.Join(root, filepath.FromSlash(relativePath))
		if info, err := os.Stat(candidate); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}
