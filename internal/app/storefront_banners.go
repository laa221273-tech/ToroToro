package app

import (
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

type publicPartnerBanner struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	ImageURL string `json:"imageUrl"`
	LinkURL  string `json:"linkUrl"`
}

type partnerBanner struct {
	publicPartnerBanner
	StartsAt    *time.Time `json:"startsAt"`
	EndsAt      *time.Time `json:"endsAt"`
	Enabled     bool       `json:"enabled"`
	Impressions int64      `json:"impressions"`
	Clicks      int64      `json:"clicks"`
}

const activePartnerBanner = `enabled AND (starts_at IS NULL OR starts_at <= statement_timestamp())
	AND (ends_at IS NULL OR statement_timestamp() < ends_at)`

const partnerBannerColumns = "id::text, title, image_url, link_url, starts_at, ends_at, enabled, impressions, clicks"

func (value *partnerBanner) scan(row pgx.Row) error {
	return row.Scan(&value.ID, &value.Title, &value.ImageURL, &value.LinkURL, &value.StartsAt, &value.EndsAt,
		&value.Enabled, &value.Impressions, &value.Clicks)
}

func (api catalogAPI) bannerImpression(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !checkPathID(w, id, "id") {
		return
	}
	tag, err := api.db.Exec(r.Context(), `
		UPDATE storefront_partner_banners SET impressions=impressions+1 WHERE id=$1 AND `+activePartnerBanner, id)
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		handleCatalogError(w, pgx.ErrNoRows)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (api catalogAPI) bannerClick(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	id := r.PathValue("id")
	if !checkPathID(w, id, "id") {
		return
	}
	var destination string
	if err := api.db.QueryRow(r.Context(), `
		UPDATE storefront_partner_banners SET clicks=clicks+1 WHERE id=$1 AND `+activePartnerBanner+`
		RETURNING link_url`, id).Scan(&destination); err != nil {
		handleCatalogError(w, err)
		return
	}
	http.Redirect(w, r, destination, http.StatusFound)
}

func (api catalogAPI) listBanners(w http.ResponseWriter, r *http.Request, _ adminSession) {
	ctx := r.Context()
	banners := []partnerBanner{}
	err := pgx.BeginTxFunc(ctx, api.db, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT "+partnerBannerColumns+" FROM storefront_partner_banners ORDER BY title, id")
		if err != nil {
			return err
		}
		banners, err = pgx.AppendRows(banners, rows, func(row pgx.CollectableRow) (partnerBanner, error) {
			var value partnerBanner
			err := value.scan(row)
			return value, err
		})
		return err
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Banners []partnerBanner `json:"banners"`
	}{Banners: banners})
}

func validPartnerURL(raw string, allowMedia bool) bool {
	if len(raw) > 2048 || strings.ContainsRune(raw, '\\') || strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return false
	}
	value, err := url.Parse(raw)
	if err != nil || value.User != nil {
		return false
	}
	if allowMedia && value.Scheme == "" && value.Host == "" {
		return strings.HasPrefix(raw, "/media/") && len(value.Path) > len("/media/") && !strings.Contains(value.Path, "\\")
	}
	return (value.Scheme == "https" || value.Scheme == "http") && value.Hostname() != ""
}

func (api catalogAPI) saveBanner(w http.ResponseWriter, r *http.Request, session adminSession) {
	var input struct {
		Title    string     `json:"title"`
		ImageURL string     `json:"imageUrl"`
		LinkURL  string     `json:"linkUrl"`
		StartsAt *time.Time `json:"startsAt"`
		EndsAt   *time.Time `json:"endsAt"`
		Enabled  *bool      `json:"enabled"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	input.ImageURL, input.LinkURL = strings.TrimSpace(input.ImageURL), strings.TrimSpace(input.LinkURL)
	switch {
	case !validOrderText(input.Title, 1, 150):
		apiError(w, http.StatusBadRequest, "Укажите название баннера до 150 символов.", "title")
		return
	case !validPartnerURL(input.ImageURL, true):
		apiError(w, http.StatusBadRequest, "Укажите HTTP(S)-адрес изображения или путь /media/.", "imageUrl")
		return
	case !validPartnerURL(input.LinkURL, false):
		apiError(w, http.StatusBadRequest, "Укажите HTTP(S)-адрес страницы партнёра.", "linkUrl")
		return
	case input.Enabled == nil:
		apiError(w, http.StatusBadRequest, "Укажите, включён ли баннер.", "enabled")
		return
	}
	if !validateStorefrontPeriod(w, input.StartsAt, input.EndsAt) {
		return
	}
	id := r.PathValue("id")
	if id != "" && !checkPathID(w, id, "id") {
		return
	}
	status := http.StatusOK
	var saved partnerBanner
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		args := []any{input.Title, input.ImageURL, input.LinkURL, input.StartsAt, input.EndsAt, *input.Enabled}
		if id == "" {
			status = http.StatusCreated
			if err := saved.scan(tx.QueryRow(ctx, `
				INSERT INTO storefront_partner_banners (title, image_url, link_url, starts_at, ends_at, enabled)
				VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+partnerBannerColumns, args...)); err != nil {
				return err
			}
			return recordAudit(ctx, tx, session, "storefront_banner", saved.ID, "create", nil, saved)
		}
		var before partnerBanner
		if err := before.scan(tx.QueryRow(ctx, "SELECT "+partnerBannerColumns+" FROM storefront_partner_banners WHERE id=$1 FOR UPDATE", id)); err != nil {
			return err
		}
		if err := saved.scan(tx.QueryRow(ctx, `
			UPDATE storefront_partner_banners SET title=$1, image_url=$2, link_url=$3, starts_at=$4, ends_at=$5, enabled=$6
			WHERE id=$7 RETURNING `+partnerBannerColumns, append(args, id)...)); err != nil {
			return err
		}
		return recordAudit(ctx, tx, session, "storefront_banner", id, "update", before, saved)
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, status, saved)
}

func (api catalogAPI) deleteBanner(w http.ResponseWriter, r *http.Request, session adminSession) {
	id := r.PathValue("id")
	if !checkPathID(w, id, "id") {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var before partnerBanner
		if err := before.scan(tx.QueryRow(ctx, "DELETE FROM storefront_partner_banners WHERE id=$1 RETURNING "+partnerBannerColumns, id)); err != nil {
			return err
		}
		return recordAudit(ctx, tx, session, "storefront_banner", id, "delete", before, nil)
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
