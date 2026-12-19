package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"LISTEN_ADDR", "LOG_FILE", "ALLOWED_DOMAIN", "CACHE_EXPIRE", "TRUST_X_IP_PROTO", "TRUST_X_REAL_IP", "ALLOW_REGISTER", "PROXY_LOCAL_RANGE", "DB_FILE", "ADMIN_USER", "ADMIN_PW", "TOKEN_EXPIRE"} {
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
	path := writeINI(t, "ALLOWED_DOMAIN = all\nLOG_FILE = /tmp/radio-logs.log\nCACHE_EXPIRE = 20m\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AllowedDomain != "all" || cfg.LogFile != "/tmp/radio-logs.log" || cfg.ListenAddr != ":8080" {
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

func TestTrustXIPProto(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")

	cfg, err := Load(path)
	if err != nil || cfg.TrustXIPProto {
		t.Fatalf("default TrustXIPProto = %v, err = %v; want false", cfg.TrustXIPProto, err)
	}
	t.Setenv("TRUST_X_IP_PROTO", "true")
	cfg, err = Load(path)
	if err != nil || !cfg.TrustXIPProto {
		t.Errorf("TrustXIPProto = %v, err = %v; want true", cfg.TrustXIPProto, err)
	}
}

func TestOldTrustXRealIPIsRefused(t *testing.T) {
	clearEnv(t)
	if _, err := Load(writeINI(t, "ALLOWED_DOMAIN = all\nTRUST_X_REAL_IP = true\n")); err == nil {
		t.Error("Load accepted the renamed key TRUST_X_REAL_IP")
	}
}

func TestAllowRegister(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")

	cfg, err := Load(path)
	if err != nil || !cfg.AllowRegister {
		t.Fatalf("default AllowRegister = %v, err = %v; want true", cfg.AllowRegister, err)
	}
	t.Setenv("ALLOW_REGISTER", "false")
	cfg, err = Load(path)
	if err != nil || cfg.AllowRegister {
		t.Errorf("AllowRegister = %v, err = %v; want false from environment", cfg.AllowRegister, err)
	}
}

func TestProxyLocalRange(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")

	cfg, err := Load(path)
	if err != nil || cfg.ProxyLocalRange {
		t.Fatalf("default ProxyLocalRange = %v, err = %v; want false", cfg.ProxyLocalRange, err)
	}
	t.Setenv("PROXY_LOCAL_RANGE", "true")
	cfg, err = Load(path)
	if err != nil || !cfg.ProxyLocalRange {
		t.Errorf("ProxyLocalRange = %v, err = %v; want true from environment", cfg.ProxyLocalRange, err)
	}
	t.Setenv("PROXY_LOCAL_RANGE", "maybe")
	if _, err := Load(path); err == nil {
		t.Error("invalid PROXY_LOCAL_RANGE accepted")
	}
}

func TestAllowedDomainRequired(t *testing.T) {
	clearEnv(t)
	if _, err := Load(filepath.Join(t.TempDir(), "missing.ini")); err == nil {
		t.Fatal("expected error when ALLOWED_DOMAIN is unset")
	}
}

func TestDatabaseAndAdminKeys(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\nADMIN_USER = admin\nADMIN_PW = secret-pw\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBFile != "radio-api.db" || cfg.AdminUser != "admin" || cfg.AdminPW != "secret-pw" {
		t.Errorf("unexpected config: %+v", cfg)
	}
	t.Setenv("DB_FILE", "/data/api.db")
	cfg, err = Load(path)
	if err != nil || cfg.DBFile != "/data/api.db" {
		t.Errorf("DBFile = %q, err = %v; want /data/api.db", cfg.DBFile, err)
	}
}

func TestTokenExpire(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")

	cfg, err := Load(path)
	if err != nil || cfg.TokenExpire != 2*time.Hour {
		t.Fatalf("default TokenExpire = %v, err = %v; want 2h", cfg.TokenExpire, err)
	}
	t.Setenv("TOKEN_EXPIRE", "30m")
	cfg, err = Load(path)
	if err != nil || cfg.TokenExpire != 30*time.Minute {
		t.Errorf("TokenExpire = %v, err = %v; want 30m", cfg.TokenExpire, err)
	}
	t.Setenv("TOKEN_EXPIRE", "0")
	if _, err := Load(path); err == nil {
		t.Error("TOKEN_EXPIRE=0: expected error")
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
