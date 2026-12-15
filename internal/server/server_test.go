package server

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KIMB-technologies/Radio-API/internal/access"
)

func TestRouteGroupsArePlaceholders(t *testing.T) {
	filter, err := access.New("all", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	h := New(filter, log.New(io.Discard, "", 0), false, placeholder("JSON API"), placeholder("web interface"))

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
			h := New(filter, log.New(io.Discard, "", 0), tc.trust, placeholder("JSON API"), placeholder("web interface"))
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
