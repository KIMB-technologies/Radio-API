package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"LISTEN_ADDR", "LOG_DIR", "ALLOWED_DOMAIN", "CACHE_EXPIRE", "TRUST_X_REAL_IP"} {
		t.Setenv(key, "")
	}
}

func writeINI(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "radio-api.ini")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFromINI(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\nLOG_DIR = /tmp/radio-logs\nCACHE_EXPIRE = 20m\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AllowedDomain != "all" || cfg.LogDir != "/tmp/radio-logs" || cfg.ListenAddr != ":8080" {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if cfg.CacheExpire != 20*time.Minute {
		t.Errorf("CacheExpire = %v, want 20m", cfg.CacheExpire)
	}
}

func TestEnvOverridesINI(t *testing.T) {
	clearEnv(t)
	t.Setenv("ALLOWED_DOMAIN", "example.org")
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AllowedDomain != "example.org" {
		t.Errorf("AllowedDomain = %q, want example.org", cfg.AllowedDomain)
	}
}

func TestTrustXRealIP(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")

	cfg, err := Load(path)
	if err != nil || cfg.TrustXRealIP {
		t.Fatalf("default TrustXRealIP = %v, err = %v; want false", cfg.TrustXRealIP, err)
	}
	t.Setenv("TRUST_X_REAL_IP", "true")
	cfg, err = Load(path)
	if err != nil || !cfg.TrustXRealIP {
		t.Errorf("TrustXRealIP = %v, err = %v; want true", cfg.TrustXRealIP, err)
	}
}

func TestAllowedDomainRequired(t *testing.T) {
	clearEnv(t)
	if _, err := Load(filepath.Join(t.TempDir(), "missing.ini")); err == nil {
		t.Fatal("expected error when ALLOWED_DOMAIN is unset")
	}
}

func TestParseDuration(t *testing.T) {
	valid := map[string]time.Duration{"1200": 1200 * time.Second, "2h": 2 * time.Hour, "0": 0}
	for in, want := range valid {
		got, err := parseDuration(in)
		if err != nil || got != want {
			t.Errorf("parseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"-5", "soon"} {
		if _, err := parseDuration(bad); err == nil {
			t.Errorf("parseDuration(%q): expected error", bad)
		}
	}
}
