package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	for _, key := range []string{"HTTP_ADDR", "DATABASE_URL", "SITE_DIR", "ADMIN_DIR", "MEDIA_DIR"} {
		t.Setenv(key, "")
	}

	cfg := Load()
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.SiteDir != "web/site/dist" || cfg.AdminDir != "web/admin/dist" || cfg.MediaDir != "media" {
		t.Fatalf("unexpected web defaults: %+v", cfg)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("HTTP_ADDR", "127.0.0.1:9090")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("SITE_DIR", "/site")
	t.Setenv("ADMIN_DIR", "/admin")
	t.Setenv("MEDIA_DIR", "/media")

	cfg := Load()
	if cfg.HTTPAddr != "127.0.0.1:9090" || cfg.DatabaseURL != "postgres://example" {
		t.Fatalf("unexpected network config: %+v", cfg)
	}
	if cfg.SiteDir != "/site" || cfg.AdminDir != "/admin" || cfg.MediaDir != "/media" {
		t.Fatalf("unexpected path config: %+v", cfg)
	}
}
