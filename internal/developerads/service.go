// Package developerads serves the independent T&S advertising site and API.
package developerads

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"torotoro/internal/adslot"
)

//go:embed web/*
var assets embed.FS

type service struct {
	db *pgxpool.Pool
}

func Handler(db *pgxpool.Pool) http.Handler {
	s := service{db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health/ready", s.ready)
	mux.HandleFunc("GET /api/v1/banner", s.publicBanner)
	mux.HandleFunc("POST /api/v1/admin/session", s.login)
	mux.HandleFunc("GET /api/v1/admin/session", s.protected(false, s.currentSession))
	mux.HandleFunc("DELETE /api/v1/admin/session", s.protected(true, s.logout))
	mux.HandleFunc("GET /api/v1/admin/banner", s.protected(false, s.getBanner))
	mux.HandleFunc("PUT /api/v1/admin/banner", s.protected(true, s.putBanner))
	mux.HandleFunc("GET /api/v1/admin/audit", s.protected(false, s.audit))
	mux.HandleFunc("GET /{$}", staticAsset("web/index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /panel.js", staticAsset("web/panel.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /panel.css", staticAsset("web/panel.css", "text/css; charset=utf-8"))
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src https:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		protected.ServeHTTP(w, r.WithContext(ctx))
	})
}

func staticAsset(name, contentType string) http.HandlerFunc {
	body, err := assets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(body)
	}
}

func (s service) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s service) publicBanner(w http.ResponseWriter, r *http.Request) {
	banner, err := s.banner(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	var result adslot.Response
	if banner != nil && banner.Enabled && banner.Banner.Valid() {
		result.Banner = &banner.Banner
	}
	writeJSON(w, http.StatusOK, result)
}

func (s service) getBanner(w http.ResponseWriter, r *http.Request, _ session) {
	banner, err := s.banner(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bannerResponse{Banner: banner})
}

func (s service) putBanner(w http.ResponseWriter, r *http.Request, current session) {
	var body struct {
		adslot.Banner
		Enabled *bool `json:"enabled"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if !body.Banner.Valid() || body.Enabled == nil {
		apiError(w, http.StatusBadRequest, "Укажите название до 120 символов и две ссылки HTTPS.")
		return
	}
	banner := adminBanner{Banner: body.Banner, Enabled: *body.Enabled}
	if err := s.saveBanner(r.Context(), current.accountID, banner); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bannerResponse{Banner: &banner})
}

type auditEntry struct {
	Action     string       `json:"action"`
	Actor      string       `json:"actor"`
	OccurredAt time.Time    `json:"occurredAt"`
	Previous   *adminBanner `json:"previous"`
	Banner     *adminBanner `json:"banner"`
}

func (s service) audit(w http.ResponseWriter, r *http.Request, _ session) {
	rows, err := s.db.Query(r.Context(), `
		SELECT x.action, a.username, x.occurred_at, x.previous_banner, x.banner
		FROM ts_ad_audit x JOIN ts_ad_accounts a ON x.actor_id = a.id
		ORDER BY x.id DESC LIMIT 100 `)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()

	entries := make([]auditEntry, 0)
	for rows.Next() {
		var entry auditEntry
		if err := rows.Scan(&entry.Action, &entry.Actor, &entry.OccurredAt, &entry.Previous, &entry.Banner); err != nil {
			internalError(w, err)
			return
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]auditEntry{"entries": entries})
}

func readJSON(w http.ResponseWriter, r *http.Request, result any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
	d.DisallowUnknownFields()
	if err := d.Decode(result); err != nil || !errors.Is(d.Decode(new(any)), io.EOF) {
		apiError(w, http.StatusBadRequest, "Некорректный запрос.")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func apiError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"message": message})
}

func internalError(w http.ResponseWriter, err error) {
	slog.Error("T&S request failed", "error", err)
	apiError(w, http.StatusInternalServerError, "Сервис временно недоступен.")
}
