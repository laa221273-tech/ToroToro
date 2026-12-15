package app

import (
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func (api catalogAPI) registerStorefront(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/storefront", api.publicStorefront)
	mux.HandleFunc("POST /api/v1/storefront/banners/{id}/impression", api.bannerImpression)
	mux.HandleFunc("GET /api/v1/storefront/banners/{id}/click", api.bannerClick)
	mux.HandleFunc("GET /api/v1/admin/storefront", api.protected(false, api.getStorefrontContent))
	mux.HandleFunc("PUT /api/v1/admin/storefront", api.protected(true, api.updateStorefrontContent))
	mux.HandleFunc("GET /api/v1/admin/storefront/seller", api.protected(false, api.getSellerProfile))
	mux.HandleFunc("PUT /api/v1/admin/storefront/seller", api.protected(true, api.saveSellerProfile))
	mux.HandleFunc("GET /api/v1/admin/storefront/banners", api.protected(false, api.listBanners))
	mux.HandleFunc("POST /api/v1/admin/storefront/banners", api.protected(true, api.saveBanner))
	mux.HandleFunc("PUT /api/v1/admin/storefront/banners/{id}", api.protected(true, api.saveBanner))
	mux.HandleFunc("DELETE /api/v1/admin/storefront/banners/{id}", api.protected(true, api.deleteBanner))
	mux.HandleFunc("GET /api/v1/admin/storefront/promotions", api.protected(false, api.listPromotions))
	mux.HandleFunc("PUT /api/v1/admin/storefront/promotions/{itemId}", api.protected(true, api.savePromotion))
	mux.HandleFunc("DELETE /api/v1/admin/storefront/promotions/{itemId}", api.protected(true, api.deletePromotion))
}

type storefrontContent struct {
	Message  string `json:"message"`
	Delivery string `json:"delivery"`
	Contacts string `json:"contacts"`
	Privacy  string `json:"privacy"`
	Terms    string `json:"terms"`
}

type storefront struct {
	Message       string                `json:"message"`
	Delivery      string                `json:"delivery"`
	Privacy       string                `json:"privacy"`
	Terms         string                `json:"terms"`
	Banners       []publicPartnerBanner `json:"banners"`
	SellerProfile *sellerProfile        `json:"sellerProfile,omitempty"`
}

const storefrontContentSelect = "SELECT message, delivery, contacts, privacy, terms FROM storefront_content WHERE singleton"
const storefrontContentID = "00000000-0000-0000-0000-000000000001"

func validateStorefrontPeriod(w http.ResponseWriter, startsAt, endsAt *time.Time) bool {
	if startsAt != nil {
		*startsAt = startsAt.UTC().Truncate(time.Microsecond)
		if startsAt.Year() < 1 || startsAt.Year() > 9999 {
			apiError(w, http.StatusBadRequest, "Укажите допустимую дату начала.", "startsAt")
			return false
		}
	}
	if endsAt != nil {
		*endsAt = endsAt.UTC().Truncate(time.Microsecond)
		if endsAt.Year() < 1 || endsAt.Year() > 9999 || (startsAt != nil && !startsAt.Before(*endsAt)) {
			apiError(w, http.StatusBadRequest, "Укажите допустимую дату окончания после начала периода.", "endsAt")
			return false
		}
	}
	return true
}

func (value *storefrontContent) scan(row pgx.Row) error {
	return row.Scan(&value.Message, &value.Delivery, &value.Contacts, &value.Privacy, &value.Terms)
}

func (api catalogAPI) publicStorefront(w http.ResponseWriter, r *http.Request) {
	var value storefront
	row := api.db.QueryRow(r.Context(), `
		SELECT message, delivery, privacy, terms, COALESCE((
			SELECT jsonb_agg(jsonb_build_object('id', id, 'title', title, 'imageUrl', image_url, 'linkUrl', link_url)
				ORDER BY title, id)
			FROM storefront_partner_banners WHERE `+activePartnerBanner+`
		), '[]'::jsonb), `+sellerProfileJSON+`
		FROM storefront_content WHERE singleton`)
	if err := row.Scan(&value.Message, &value.Delivery, &value.Privacy, &value.Terms, &value.Banners, &value.SellerProfile); err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (api catalogAPI) getStorefrontContent(w http.ResponseWriter, r *http.Request, _ adminSession) {
	var value storefrontContent
	if err := value.scan(api.db.QueryRow(r.Context(), storefrontContentSelect)); err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (api catalogAPI) updateStorefrontContent(w http.ResponseWriter, r *http.Request, session adminSession) {
	var input struct {
		Message  *string `json:"message"`
		Delivery *string `json:"delivery"`
		Contacts *string `json:"contacts"`
		Privacy  *string `json:"privacy"`
		Terms    *string `json:"terms"`
		Consent  *string `json:"consent"` // Accepted from older admin clients without updating the archived text.
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var value storefrontContent
	for _, field := range []struct {
		key   string
		input *string
		dst   *string
		limit int
	}{
		{"message", input.Message, &value.Message, 1000},
		{"delivery", input.Delivery, &value.Delivery, 6000},
		{"contacts", input.Contacts, &value.Contacts, 6000},
		{"privacy", input.Privacy, &value.Privacy, 16000},
		{"terms", input.Terms, &value.Terms, 16000},
	} {
		if field.input == nil {
			if field.key == "contacts" {
				continue
			}
			apiError(w, http.StatusBadRequest, "Передайте текст или пустую строку.", field.key)
			return
		}
		*field.dst = strings.TrimSpace(*field.input)
		if utf8.RuneCountInString(*field.dst) > field.limit || strings.ContainsFunc(*field.dst, func(r rune) bool {
			return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
		}) {
			apiError(w, http.StatusBadRequest, "Проверьте длину и символы текста.", field.key)
			return
		}
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var before storefrontContent
		if err := before.scan(tx.QueryRow(ctx, storefrontContentSelect+" FOR UPDATE")); err != nil {
			return err
		}
		if input.Contacts == nil {
			value.Contacts = before.Contacts
		}
		if before == value {
			return nil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE storefront_content SET message=$1, delivery=$2, contacts=$3, privacy=$4, terms=$5 WHERE singleton`,
			value.Message, value.Delivery, value.Contacts, value.Privacy, value.Terms); err != nil {
			return err
		}
		return recordAudit(ctx, tx, session, "storefront_content", storefrontContentID, "update", before, value)
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}
