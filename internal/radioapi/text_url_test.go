package radioapi

import (
	"testing"

	"kimb-technologies.eu/radio-api/internal/service"
)

// TestLogoKeepsOutsideHTTP checks the scheme of a logo outside, as the writers clean it: an http logo stays http
// for a radio on HTTPS (its server may have no HTTPS), and an https logo becomes http for a radio on plain HTTP
// (the radio may not speak HTTPS). Links of this server follow the request.
func TestLogoKeepsOutsideHTTP(t *testing.T) {
	tests := []struct {
		secure    bool
		logo, out string
	}{
		{true, "http://logo.example/a.png", "http://logo.example/a.png"},
		{true, "https://logo.example/a.png", "https://logo.example/a.png"},
		{false, "https://logo.example/a.png", "http://logo.example/a.png"},
		{false, "http://logo.example/a.png", "http://logo.example/a.png"},
	}
	for _, tt := range tests {
		tx := Text{Secure: tt.secure, Base: "http://radio.example/"}
		if got := tx.CleanURL(tx.Image(service.Image{URL: tt.logo}), false); got != tt.out {
			t.Errorf("secure=%v %s: got %s, want %s", tt.secure, tt.logo, got, tt.out)
		}
	}
	tx := Text{Secure: true, Base: "https://radio.example/"}
	if got := tx.CleanURL(tx.Image(service.Image{}), false); got != "https://radio.example/logo-default.png" {
		t.Errorf("default image on HTTPS = %s", got)
	}
}
