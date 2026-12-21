package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHealthzURL(t *testing.T) {
	tests := []struct {
		listen string
		want   string
	}{
		{":8080", "http://127.0.0.1:8080/api/healthz"},
		{"0.0.0.0:9000", "http://127.0.0.1:9000/api/healthz"},
		{"[::]:8080", "http://127.0.0.1:8080/api/healthz"},
		{"192.168.1.5:8080", "http://192.168.1.5:8080/api/healthz"},
		{"localhost:8080", "http://localhost:8080/api/healthz"},
		{"[::1]:8080", "http://[::1]:8080/api/healthz"},
	}
	for _, tt := range tests {
		got, err := healthzURL(tt.listen)
		if err != nil {
			t.Errorf("healthzURL(%q) error: %v", tt.listen, err)
			continue
		}
		if got != tt.want {
			t.Errorf("healthzURL(%q) = %q, want %q", tt.listen, got, tt.want)
		}
	}
	if _, err := healthzURL("8080"); err == nil {
		t.Error(`healthzURL("8080") gave no error, want one: the address has no host:port form`)
	}
}

// healthServer serves /api/healthz with status and returns the address it listens on.
func healthServer(t *testing.T, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/healthz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func TestCheckHealth(t *testing.T) {
	ok := healthServer(t, http.StatusOK)
	if err := checkHealth("http://"+ok+"/api/healthz", time.Second); err != nil {
		t.Errorf("200 answer: %v", err)
	}

	down := healthServer(t, http.StatusServiceUnavailable)
	if err := checkHealth("http://"+down+"/api/healthz", time.Second); err == nil {
		t.Error("503 answer gave no error")
	}

	// a port with nothing listening on it
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	if err := checkHealth("http://"+addr+"/api/healthz", time.Second); err == nil {
		t.Error("no listener gave no error")
	}
}

// TestRunHealthz runs the subcommand with a config file: LISTEN_ADDR decides where it asks.
func TestRunHealthz(t *testing.T) {
	t.Setenv("ALLOWED_DOMAIN", "all")

	up := healthServer(t, http.StatusOK)
	t.Setenv("LISTEN_ADDR", up)
	if code := runHealthz([]string{"-config", filepath.Join(t.TempDir(), "radio-api.ini")}, io.Discard); code != 0 {
		t.Errorf("healthy app: exit code %d, want 0", code)
	}

	down := healthServer(t, http.StatusServiceUnavailable)
	t.Setenv("LISTEN_ADDR", down)
	if code := runHealthz([]string{"-config", filepath.Join(t.TempDir(), "radio-api.ini")}, io.Discard); code != 1 {
		t.Errorf("unhealthy app: exit code %d, want 1", code)
	}

	// Without a config file the subcommand must not create one: it only reads the settings.
	cfgPath := filepath.Join(t.TempDir(), "missing.ini")
	t.Setenv("LISTEN_ADDR", up)
	if code := runHealthz([]string{"-config", cfgPath}, io.Discard); code != 0 {
		t.Errorf("missing config file with environment settings: exit code %d, want 0", code)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Errorf("healthz created %s (stat error %v)", cfgPath, err)
	}

	if code := runHealthz([]string{"-no-such-flag"}, io.Discard); code != 2 {
		t.Errorf("wrong flag: exit code %d, want 2", code)
	}
}
