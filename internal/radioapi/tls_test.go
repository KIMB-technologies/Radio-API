package radioapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The base URL of the links a radio gets follows the scheme of the request: https over TLS, or behind a
// proxy that sets X-Forwarded-Proto (only if TRUST_X_IP_PROTO allows it, which server.New enforces).
func TestTextForFollowsTheScheme(t *testing.T) {
	c, _ := newTestCore(t, fakeRadioBrowser())

	tests := []struct {
		name   string
		target string
		header map[string]string
		base   string
		secure bool
	}{
		{"plain HTTP", "http://radio.example:8080/", nil, "http://radio.example:8080/", false},
		{"HTTPS listener", "https://radio.example:8443/", nil, "https://radio.example:8443/", true},
		{"proxy sets https", "http://radio.example/", map[string]string{"X-Forwarded-Proto": "https"}, "https://radio.example/", true},
		{"proxy sets http", "http://radio.example/", map[string]string{"X-Forwarded-Proto": "http"}, "http://radio.example/", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, tt.target, nil)
			for k, v := range tt.header {
				r.Header.Set(k, v)
			}
			txt := c.textFor(r, "en")
			if txt.Base != tt.base || txt.Secure != tt.secure {
				t.Errorf("textFor = base %q secure %v; want base %q secure %v", txt.Base, txt.Secure, tt.base, tt.secure)
			}
		})
	}
}
