package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"torotoro/internal/adslot"
)

const tsAdResponseLimit = 12 * 1024

func tsAdHandler(origin string) http.HandlerFunc {
	endpoint := tsAdEndpoint(origin)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{
		Timeout:       500 * time.Millisecond,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var result adslot.Response
		if endpoint != "" {
			result = fetchTSAd(client, endpoint, r)
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func tsAdEndpoint(origin string) string {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ""
	}
	u.Path = "/api/v1/banner"
	return u.String()
}

func fetchTSAd(client *http.Client, endpoint string, original *http.Request) adslot.Response {
	// Build a new request to the configured endpoint. Requests do not inherit
	// the storefront path, search parameters, cookies, or any incoming header.
	req, err := http.NewRequestWithContext(original.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		return adslot.Response{}
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return adslot.Response{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return adslot.Response{}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, tsAdResponseLimit+1))
	var result adslot.Response
	if err != nil || len(body) > tsAdResponseLimit || json.Unmarshal(body, &result) != nil ||
		result.Banner == nil || !result.Banner.Valid() {
		return adslot.Response{}
	}
	return result
}
