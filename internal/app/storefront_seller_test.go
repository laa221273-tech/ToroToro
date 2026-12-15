package app

import (
	"net/http"
	"strings"
	"testing"
)

func TestStorefrontSellerProfileSettings(t *testing.T) {
	f := newOperationsFixture(t)
	const adminPath = "/api/v1/admin/storefront/seller"
	const publicPath = "/api/v1/storefront"
	readPublic := func() storefront {
		return catalogJSON[storefront](t, f.guest.json(http.MethodGet, publicPath, nil, http.StatusOK))
	}
	if profile := readPublic().SellerProfile; profile != nil {
		t.Fatalf("initial public profile = %+v, want omitted", profile)
	}
	initial := catalogJSON[sellerProfileResponse](t, f.admin.json(http.MethodGet, adminPath, nil, http.StatusOK))
	if initial.Profile != nil {
		t.Fatalf("initial admin profile = %+v, want null", initial.Profile)
	}
	f.guest.json(http.MethodGet, adminPath, nil, http.StatusUnauthorized)
	profile := sellerProfile{
		LegalName:            "ИП Тестовый продавец",
		OGRNIP:               "300000000000001",
		RegisteringAuthority: "Тестовый регистрирующий орган",
		RegisteredAddress:    "Тестовый адрес, 1",
		AppealEmail:          "seller@example.invalid",
		Phone:                "8 (900) 000-00-00",
	}
	noCSRF := f.admin
	noCSRF.csrf = ""
	noCSRF.json(http.MethodPut, adminPath, profile, http.StatusForbidden)
	invalid := profile
	invalid.OGRNIP = "30000000000000a"
	f.admin.json(http.MethodPut, adminPath, invalid, http.StatusBadRequest)
	invalid = profile
	invalid.AppealEmail = ""
	f.admin.json(http.MethodPut, adminPath, invalid, http.StatusBadRequest)
	invalid.AppealEmail = "Тестовый продавец <seller@example.invalid>"
	f.admin.json(http.MethodPut, adminPath, invalid, http.StatusBadRequest)

	saved := catalogJSON[sellerProfileResponse](t, f.admin.json(http.MethodPut, adminPath, profile, http.StatusOK))
	profile.Phone = "+79000000000"
	if saved.Profile == nil || *saved.Profile != profile {
		t.Fatalf("saved profile = %+v, want %+v", saved.Profile, profile)
	}
	if actual := readPublic().SellerProfile; actual == nil || *actual != profile {
		t.Fatalf("published profile = %+v, want %+v", actual, profile)
	}
	f.admin.json(http.MethodPut, "/api/v1/admin/storefront", storefrontContent{Contacts: "Пункт выдачи"}, http.StatusOK)
	f.admin.json(http.MethodPut, "/api/v1/admin/storefront", map[string]string{
		"message": "Объявление", "delivery": "", "privacy": "", "terms": "",
	}, http.StatusOK)
	if actual := catalogJSON[storefrontContent](t, f.admin.json(http.MethodGet, "/api/v1/admin/storefront", nil, http.StatusOK)); actual.Contacts != "Пункт выдачи" {
		t.Fatalf("legacy contact text was not preserved: %+v", actual)
	}
	public := f.guest.json(http.MethodGet, publicPath, nil, http.StatusOK)
	if strings.Contains(string(public.body), `"contacts"`) {
		t.Fatal("legacy contact text is present on the public storefront")
	}
	if actual := catalogJSON[storefront](t, public); actual.SellerProfile == nil || *actual.SellerProfile != profile {
		t.Fatalf("editing existing storefront contact text changed profile: %+v", actual)
	}
	profile.AppealEmail = ""
	profile.AppealPostalAddress = profile.RegisteredAddress
	f.admin.json(http.MethodPut, adminPath, profile, http.StatusOK)
	f.admin.json(http.MethodPut, adminPath, profile, http.StatusOK)
	if actual := readPublic().SellerProfile; actual == nil || *actual != profile {
		t.Fatalf("updated profile = %+v, want %+v", actual, profile)
	}
	var auditCount int
	if err := f.pool.QueryRow(f.ctx, `
		SELECT count(*) FROM menu_audit WHERE entity_type='storefront_content' AND admin_id IS NOT NULL AND after_state ? 'profile'`).Scan(&auditCount); err != nil || auditCount != 2 {
		t.Fatalf("seller profile audit entries = %d (%v), want 2", auditCount, err)
	}
}
