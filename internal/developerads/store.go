package developerads

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"torotoro/internal/adminauth"
	"torotoro/internal/adslot"
)

//go:embed schema.sql
var schema string

func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, schema)
	return err
}

func CreateAccount(ctx context.Context, db *pgxpool.Pool, login string, input io.Reader) error {
	login, valid := adminauth.NormalizeLogin(login)
	if !valid {
		return errors.New("use a login of 3 to 80 Latin letters, digits or . _ @ + -")
	}
	raw, err := io.ReadAll(io.LimitReader(input, adminauth.MaxPasswordLength+3))
	if err != nil {
		return err
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if strings.ContainsAny(password, "\r\n") {
		return errors.New("supply one password on standard input")
	}
	hash, err := adminauth.HashPassword(password)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "INSERT INTO ts_ad_accounts (username, password_hash) VALUES ($1, $2)", login, hash)
	return err
}

type adminBanner struct {
	adslot.Banner
	Enabled bool `json:"enabled"`
}

type bannerResponse struct {
	Banner *adminBanner `json:"banner"`
}

func (s service) banner(ctx context.Context) (*adminBanner, error) {
	var raw []byte
	err := s.db.QueryRow(ctx, "SELECT banner FROM ts_ad_slot WHERE singleton").Scan(&raw)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	var banner adminBanner
	return &banner, json.Unmarshal(raw, &banner)
}

func (s service) saveBanner(ctx context.Context, account int64, banner adminBanner) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var raw []byte
	if err := tx.QueryRow(ctx, "SELECT banner FROM ts_ad_slot WHERE singleton FOR UPDATE").Scan(&raw); err != nil {
		return err
	}
	action := "create"
	if len(raw) != 0 {
		var previous adminBanner
		if err := json.Unmarshal(raw, &previous); err != nil {
			return err
		}
		if previous == banner {
			return nil
		}
		action = "update"
		if previous.Enabled && !banner.Enabled {
			action = "disable"
		}
	}
	updated, err := json.Marshal(banner)
	if err != nil {
		return fmt.Errorf("encode banner: %w", err)
	}
	if _, err := tx.Exec(ctx, "UPDATE ts_ad_slot SET banner = $1::jsonb WHERE singleton", updated); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ts_ad_audit (actor_id, action, previous_banner, banner)
		VALUES ($1, $2, $3::jsonb, $4::jsonb) `, account, action, raw, updated); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
