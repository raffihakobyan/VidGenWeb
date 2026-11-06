package api

import (
	"net/http/httptest"
	"testing"
)

func TestLocalOriginAndHost(t *testing.T) {
	for _, o := range []string{"http://localhost:12797", "http://127.0.0.1:5173", "http://[::1]:12797", "http://localhost"} {
		if !isLocalOrigin(o) {
			t.Errorf("локальный источник отвергнут: %s", o)
		}
	}
	for _, o := range []string{"http://localhost.evil.tld", "http://127.0.0.1.evil.tld:8080", "https://evil.tld", "null", "file://"} {
		if isLocalOrigin(o) {
			t.Errorf("чужой источник принят: %s", o)
		}
	}
	for host, want := range map[string]bool{"127.0.0.1:12797": true, "localhost:12797": true, "[::1]:12797": true,
		"evil.tld:12797": false, "localhost.evil.tld": false} {
		r := httptest.NewRequest("GET", "http://x/", nil)
		r.Host = host
		if isLocalRequest(r) != want {
			t.Errorf("Host %s: ждали %v", host, want)
		}
	}
}
