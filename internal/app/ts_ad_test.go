package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"torotoro/internal/adslot"
)

func TestTSAdProjectsPublicFieldsWithoutForwardingRequest(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/api/v1/banner" || r.Method != http.MethodGet {
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL)
		}
		for _, header := range []string{"Authorization", "Cookie", "X-Forwarded-For", "X-Order-Token", "Referer"} {
			if r.Header.Get(header) != "" {
				t.Errorf("sent a guest header: %s", header)
			}
		}
		_, _ = w.Write([]byte(`{"banner":{"title":"T&S","imageUrl":"https://ads.example/banner.png","linkUrl":"https://ads.example/", "adminID":"private"},"dbUrl":"private"}`))
	}))
	defer upstream.Close()

	request := httptest.NewRequest(http.MethodGet, "/api/v1/ts-ad?token=private", nil)
	for _, header := range []string{"Authorization", "Cookie", "X-Forwarded-For", "X-Order-Token", "Referer"} {
		request.Header.Set(header, "private")
	}
	result := fetchTSAd(upstream.Client(), tsAdEndpoint(upstream.URL), request)
	body, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if result.Banner == nil || result.Banner.Title != "T&S" || strings.Contains(string(body), "private") {
		t.Fatalf("unexpected public result: %s", body)
	}
}

func TestTSAdHidesMissingInvalidAndFailedUpstream(t *testing.T) {
	for _, test := range []struct {
		name string
		code int
		body string
	}{
		{"unavailable", http.StatusServiceUnavailable, "{}"},
		{"unconfigured upstream", http.StatusOK, `{"banner":null}`},
		{"malformed", http.StatusOK, `{"banner":`},
		{"too large", http.StatusOK, strings.Repeat("x", tsAdResponseLimit+1)},
		{"unsafe HTTPS links", http.StatusOK, `{"banner":{"title":"T&S","imageUrl":"https://ads.example/banner.png","linkUrl":"javascript:alert(1)"}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.code)
				_, _ = w.Write([]byte(test.body))
			}))
			defer upstream.Close()
			request := httptest.NewRequest(http.MethodGet, "/api/v1/ts-ad", nil)
			if result := fetchTSAd(upstream.Client(), tsAdEndpoint(upstream.URL), request); result != (adslot.Response{}) {
				t.Errorf("expected no ad: %#v", result)
			}
		})
	}

	for _, origin := range []string{"", "http://ads.example", "https://ads.example/unsafe", "https://ads.example/?q=1", "https://user@ads.example"} {
		response := httptest.NewRecorder()
		tsAdHandler(origin).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/ts-ad", nil))
		if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{"banner":null}` {
			t.Errorf("unexpected response for %q: %d %s", origin, response.Code, response.Body)
		}
	}
}
