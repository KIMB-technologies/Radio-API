package server

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/access"
)

func TestRouteGroupsAreRouted(t *testing.T) {
	filter, err := access.New("all", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	h := New(filter, log.New(io.Discard, "", 0), false, placeholder("JSON API"), placeholder("web interface"), placeholder("Radio-API"))

	for _, path := range []string{"/api/", "/app/", "/some/radio/route"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("%s: status = %d, want %d", path, rec.Code, http.StatusNotImplemented)
		}
	}
}

func TestNetworkFilterUsesClientIP(t *testing.T) {
	filter, err := access.New("127.0.0.1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		trust     bool
		forwarded string
		wantCode  int
	}{
		{"header ignored by default", false, "10.0.0.5", http.StatusNotImplemented},
		{"trusted header denies outside client", true, "10.0.0.5", http.StatusForbidden},
		{"trusted header allows allowed client", true, "127.0.0.1", http.StatusNotImplemented},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := New(filter, log.New(io.Discard, "", 0), tc.trust, placeholder("JSON API"), placeholder("web interface"), placeholder("Radio-API"))
			req := httptest.NewRequest(http.MethodGet, "/api/", nil)
			req.RemoteAddr = "127.0.0.1:5000"
			req.Header.Set("X-Real-IP", tc.forwarded)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantCode)
			}
		})
	}
}

func TestProxyHeadersOnlyWhenTrusted(t *testing.T) {
	filter, err := access.New("all", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, trust := range []bool{false, true} {
		var seen http.Header
		api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = r.Header.Clone() })
		h := New(filter, log.New(io.Discard, "", 0), trust, api, placeholder("web interface"), placeholder("Radio-API"))
		req := httptest.NewRequest(http.MethodGet, "/api/", nil)
		req.Header.Set("X-Real-IP", "10.0.0.5")
		req.Header.Set("X-Forwarded-Proto", "https")
		h.ServeHTTP(httptest.NewRecorder(), req)
		for _, name := range []string{"X-Real-IP", "X-Forwarded-Proto"} {
			if got := seen.Get(name) != ""; got != trust {
				t.Errorf("trust %v: handler sees %s = %v, want %v", trust, name, got, trust)
			}
		}
	}
}

// placeholder answers 501 like a route group that is not there, standing in for one.
func placeholder(name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, name+" is not implemented yet", http.StatusNotImplemented)
	})
}

func TestFaviconIsServedFromTheBinary(t *testing.T) {
	filter, err := access.New("all", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	h := New(filter, log.New(io.Discard, "", 0), false, placeholder("JSON API"), placeholder("web interface"), placeholder("Radio-API"))

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/favicon.ico", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want %d", method, rec.Code, http.StatusOK)
		}
		if got := rec.Header().Get("Content-Type"); got != "image/x-icon" {
			t.Errorf("%s: content type = %q", method, got)
		}
		if method == http.MethodGet && !bytes.Equal(rec.Body.Bytes(), faviconICO) {
			t.Errorf("GET body differs from the embedded icon")
		}
		if method == http.MethodHead && rec.Body.Len() != 0 {
			t.Errorf("HEAD body has %d bytes, want none", rec.Body.Len())
		}
	}

	// The embedded copy must match the icon of the legacy app it was taken from.
	legacy, err := os.ReadFile("../../legacy/php/favicon.ico")
	if err != nil {
		t.Skipf("legacy icon not available: %v", err)
	}
	if !bytes.Equal(legacy, faviconICO) {
		t.Error("internal/server/favicon.ico differs from legacy/php/favicon.ico")
	}
}

// TestHealthzFromLoopbackSkipsFilter: with ALLOWED_DOMAIN not including the loopback address, only the local
// health check gets through. Everything else is filtered as before, and the peer address decides, not X-Real-IP.
func TestHealthzFromLoopbackSkipsFilter(t *testing.T) {
	// 10.0.0.1 is an IP literal, so the filter allows it without a DNS lookup; loopback is not allowed.
	filter, err := access.New("10.0.0.1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name      string
		path      string
		peer      string
		trust     bool
		forwarded string
		wantCode  int
	}{
		{"loopback IPv4 health check", "/api/healthz", "127.0.0.1:5000", false, "", http.StatusNotImplemented},
		{"loopback IPv6 health check", "/api/healthz", "[::1]:5000", false, "", http.StatusNotImplemented},
		{"loopback on another API route", "/api/version", "127.0.0.1:5000", false, "", http.StatusForbidden},
		{"loopback on the Radio-API", "/some/radio/route", "127.0.0.1:5000", false, "", http.StatusForbidden},
		{"remote health check", "/api/healthz", "192.0.2.7:5000", false, "", http.StatusForbidden},
		{"remote claims loopback in X-Real-IP", "/api/healthz", "192.0.2.7:5000", true, "127.0.0.1", http.StatusForbidden},
		{"remote claims allowed address in X-Real-IP", "/api/healthz", "192.0.2.7:5000", true, "10.0.0.1", http.StatusNotImplemented},
		{"local proxy forwards a remote client", "/api/healthz", "127.0.0.1:5000", true, "192.0.2.7", http.StatusForbidden},
		{"local proxy forwards an allowed client", "/api/healthz", "127.0.0.1:5000", true, "10.0.0.1", http.StatusNotImplemented},
		{"local proxy forwards a local client", "/api/healthz", "127.0.0.1:5000", true, "127.0.0.1", http.StatusNotImplemented},
		{"untrusted X-Real-IP is ignored", "/api/healthz", "127.0.0.1:5000", false, "192.0.2.7", http.StatusNotImplemented},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := New(filter, log.New(io.Discard, "", 0), tc.trust, placeholder("JSON API"), placeholder("web interface"), placeholder("Radio-API"))
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.RemoteAddr = tc.peer
			if tc.forwarded != "" {
				req.Header.Set("X-Real-IP", tc.forwarded)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantCode)
			}
		})
	}
}

// TestFilterIPv6Clients: ranges in ALLOWED_DOMAIN match the peer address, also a link-local one with a zone.
func TestFilterIPv6Clients(t *testing.T) {
	filter, err := access.New("2001:db8:abcd::/48, fe80::/10", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	h := New(filter, log.New(io.Discard, "", 0), false, placeholder("JSON API"), placeholder("web interface"), placeholder("Radio-API"))
	for peer, want := range map[string]int{
		"[2001:db8:abcd:1::7]:5000": http.StatusNotImplemented,
		"[fe80::1%eth0]:5000":       http.StatusNotImplemented,
		"[2001:db8:abce::7]:5000":   http.StatusForbidden,
		"192.0.2.7:5000":            http.StatusForbidden,
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/version", nil)
		req.RemoteAddr = peer
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d", peer, rec.Code, want)
		}
	}
}
