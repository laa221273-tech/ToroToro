package app

import (
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type sellerProfile struct {
	LegalName            string `json:"legalName"`
	OGRNIP               string `json:"ogrnip"`
	RegisteringAuthority string `json:"registeringAuthority"`
	RegisteredAddress    string `json:"registeredAddress"`
	AppealEmail          string `json:"appealEmail,omitempty"`
	AppealPostalAddress  string `json:"appealPostalAddress,omitempty"`
	Phone                string `json:"phone,omitempty"`
}

type sellerProfileResponse struct {
	Profile *sellerProfile `json:"profile"`
}

const sellerProfileJSON = `(SELECT jsonb_strip_nulls(jsonb_build_object(
	'legalName', legal_name, 'ogrnip', ogrnip, 'registeringAuthority', registering_authority,
	'registeredAddress', registered_address, 'appealEmail', NULLIF(appeal_email, ''),
	'appealPostalAddress', NULLIF(appeal_postal_address, ''), 'phone', NULLIF(phone, '')
)) FROM storefront_seller_profile WHERE singleton)`

var ogrnipFormat = regexp.MustCompile(`^[0-9]{15}$`)

func (value *sellerProfile) validate() error {
	for _, field := range []struct {
		name     string
		value    *string
		limit    int
		required bool
	}{
		{"legalName", &value.LegalName, 300, true},
		{"ogrnip", &value.OGRNIP, 15, true},
		{"registeringAuthority", &value.RegisteringAuthority, 300, true},
		{"registeredAddress", &value.RegisteredAddress, 500, true},
		{"appealEmail", &value.AppealEmail, 254, false},
		{"appealPostalAddress", &value.AppealPostalAddress, 500, false},
		{"phone", &value.Phone, 40, false},
	} {
		*field.value = strings.TrimSpace(*field.value)
		if field.required && *field.value == "" {
			return catalogError{http.StatusBadRequest, "Заполните обязательное поле.", field.name}
		}
		if utf8.RuneCountInString(*field.value) > field.limit || strings.ContainsFunc(*field.value, unicode.IsControl) {
			return catalogError{http.StatusBadRequest, "Проверьте длину и символы поля.", field.name}
		}
	}
	if !ogrnipFormat.MatchString(value.OGRNIP) {
		return catalogError{http.StatusBadRequest, "ОГРНИП должен состоять из 15 цифр.", "ogrnip"}
	}
	if value.AppealEmail == "" && value.AppealPostalAddress == "" {
		return catalogError{http.StatusBadRequest, "Укажите электронную почту или почтовый адрес для обращений.", "appealEmail"}
	}
	if value.AppealEmail != "" {
		address, err := mail.ParseAddress(value.AppealEmail)
		if err != nil || address.Address != value.AppealEmail {
			return catalogError{http.StatusBadRequest, "Проверьте электронную почту для обращений.", "appealEmail"}
		}
	}
	if value.Phone != "" {
		phone, ok := normalizeOrderPhone(value.Phone)
		if !ok {
			return catalogError{http.StatusBadRequest, "Проверьте телефон для покупателей.", "phone"}
		}
		value.Phone = phone
	}
	return nil
}

func (api catalogAPI) getSellerProfile(w http.ResponseWriter, r *http.Request, _ adminSession) {
	var response sellerProfileResponse
	if err := api.db.QueryRow(r.Context(), "SELECT "+sellerProfileJSON).Scan(&response.Profile); err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (api catalogAPI) saveSellerProfile(w http.ResponseWriter, r *http.Request, session adminSession) {
	var profile sellerProfile
	if !decodeJSON(w, r, &profile) {
		return
	}
	if err := profile.validate(); err != nil {
		handleCatalogError(w, err)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		// Serialize first-time saves even before there is a seller profile row to lock.
		if _, err := tx.Exec(ctx, "SELECT singleton FROM storefront_content WHERE singleton FOR UPDATE"); err != nil {
			return err
		}
		var before *sellerProfile
		if err := tx.QueryRow(ctx, "SELECT "+sellerProfileJSON).Scan(&before); err != nil {
			return err
		}
		if before != nil && *before == profile {
			return nil
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO storefront_seller_profile (legal_name, ogrnip, registering_authority,
				registered_address, appeal_email, appeal_postal_address, phone)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (singleton) DO UPDATE SET legal_name=EXCLUDED.legal_name, ogrnip=EXCLUDED.ogrnip,
				registering_authority=EXCLUDED.registering_authority, registered_address=EXCLUDED.registered_address,
				appeal_email=EXCLUDED.appeal_email, appeal_postal_address=EXCLUDED.appeal_postal_address, phone=EXCLUDED.phone`,
			profile.LegalName, profile.OGRNIP, profile.RegisteringAuthority, profile.RegisteredAddress,
			profile.AppealEmail, profile.AppealPostalAddress, profile.Phone); err != nil {
			return err
		}
		return recordAudit(ctx, tx, session, "storefront_content", storefrontContentID, "update",
			sellerProfileResponse{Profile: before}, sellerProfileResponse{Profile: &profile})
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sellerProfileResponse{Profile: &profile})
}
