package config

import (
	"os"
	"time"
)

const (
	defaultHTTPAddr = ":8080"
	defaultSiteDir  = "web/site/dist"
	defaultAdminDir = "web/admin/dist"
	defaultMediaDir = "media"
)

// Config contains the process-level settings used by the API server. PostgreSQL
// can be configured through DATABASE_URL or the standard PGHOST, PGPORT,
// PGDATABASE, PGUSER, PGPASSWORD and PGSSLMODE variables understood by pgx.
type Config struct {
	HTTPAddr               string
	DatabaseURL            string
	SiteDir                string
	AdminDir               string
	MediaDir               string
	TrustCaddyProxy        bool
	TelegramBotToken       string
	TelegramChatID         string
	TelegramAdminURL       string
	TSAdOrigin             string
	StorefrontPublicOrigin string
	ReadinessDelay         time.Duration
	ShutdownTimeout        time.Duration
}

// Load reads configuration from the environment and applies development-safe
// defaults. An empty DatabaseURL is intentional: pgx then reads libpq PG*
// variables and, if none are present, uses its own connection defaults.
func Load() Config {
	return Config{
		HTTPAddr:               valueOrDefault("HTTP_ADDR", defaultHTTPAddr),
		DatabaseURL:            os.Getenv("DATABASE_URL"),
		SiteDir:                valueOrDefault("SITE_DIR", defaultSiteDir),
		AdminDir:               valueOrDefault("ADMIN_DIR", defaultAdminDir),
		MediaDir:               valueOrDefault("MEDIA_DIR", defaultMediaDir),
		TrustCaddyProxy:        os.Getenv("TRUST_CADDY_PROXY") == "true",
		TelegramBotToken:       os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramChatID:         os.Getenv("TELEGRAM_CHAT_ID"),
		TelegramAdminURL:       os.Getenv("TELEGRAM_ADMIN_URL"),
		TSAdOrigin:             os.Getenv("TS_AD_ORIGIN"),
		StorefrontPublicOrigin: os.Getenv("STOREFRONT_PUBLIC_ORIGIN"),
		ReadinessDelay:         2 * time.Second,
		ShutdownTimeout:        10 * time.Second,
	}
}

func valueOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
