package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLoginPeer(t *testing.T) {
	tests := []struct {
		name        string
		trustProxy  bool
		forwardedIP []string
		want        string
	}{
		{name: "direct request ignores claimed address", forwardedIP: []string{"203.0.113.8"}, want: "172.20.0.1"},
		{name: "trusted proxy supplies client address", trustProxy: true, forwardedIP: []string{"203.0.113.8"}, want: "203.0.113.8"},
		{name: "ambiguous chain falls back to peer", trustProxy: true, forwardedIP: []string{"203.0.113.8, 198.51.100.2"}, want: "172.20.0.1"},
		{name: "multiple fields fall back to peer", trustProxy: true, forwardedIP: []string{"203.0.113.8", "198.51.100.2"}, want: "172.20.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/session", nil)
			request.RemoteAddr = "172.20.0.1:23456"
			for _, value := range tt.forwardedIP {
				request.Header.Add("X-Forwarded-For", value)
			}
			if got := loginPeer(request, tt.trustProxy); got != tt.want {
				t.Fatalf("login peer = %q, want %q", got, tt.want)
			}
		})
	}
}
