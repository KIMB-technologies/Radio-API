package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestWriteDefault(t *testing.T) {
	clearEnv(t)
	path := filepath.Join(t.TempDir(), "radio-api.ini")

	created, err := WriteDefault(path)
	if err != nil || !created {
		t.Fatalf("WriteDefault = %v, %v; want true, nil", created, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("file mode = %v; want 0600", info.Mode().Perm())
		}
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":8080" || cfg.LogFile != "stdout" || cfg.AllowedDomain != "all" ||
		cfg.CacheExpire != 1200*time.Second || cfg.TrustXIPProto || !cfg.AllowRegister || cfg.ProxyLocalRange || !cfg.UpdateCheck ||
		cfg.DBFile != "radio-api.db" || cfg.TokenExpire != 2*time.Hour {
		t.Errorf("generated defaults differ from Load defaults: %+v", cfg)
	}
	if cfg.AdminUser != "gopher" {
		t.Errorf("AdminUser = %q, want gopher", cfg.AdminUser)
	}
	if len(cfg.AdminPW) != 24 {
		t.Errorf("AdminPW has %d characters, want 24", len(cfg.AdminPW))
	}

	// An existing file is never overwritten.
	created, err = WriteDefault(path)
	if err != nil || created {
		t.Fatalf("second WriteDefault = %v, %v; want false, nil", created, err)
	}
	again, err := Load(path)
	if err != nil || again.AdminPW != cfg.AdminPW {
		t.Errorf("existing file was changed")
	}
}

func TestWriteDefaultPasswordsDiffer(t *testing.T) {
	clearEnv(t)
	first, err := Load(writeDefaultFile(t))
	if err != nil {
		t.Fatal(err)
	}
	second, err := Load(writeDefaultFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if first.AdminPW == second.AdminPW {
		t.Error("two generated admin passwords are equal")
	}
}

func TestWriteDefaultSkippedForEnvironment(t *testing.T) {
	clearEnv(t)
	t.Setenv("LISTEN_ADDR", ":9090")
	path := filepath.Join(t.TempDir(), "radio-api.ini")

	created, err := WriteDefault(path)
	if err != nil || created {
		t.Fatalf("WriteDefault = %v, %v; want false, nil when a setting is in the environment", created, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("config file was written although a setting is in the environment: %v", err)
	}
}

func TestINIRoundTrip(t *testing.T) {
	clearEnv(t)
	want := Defaults()
	want.AllowedDomain = "example.org, 192.0.2.7, 2001:db8::/48"
	want.AdminUser = "admin"
	want.AdminPW = "secret-pw"
	want.CacheExpire = 20 * time.Minute
	want.TokenExpire = 90 * time.Minute
	want.TrustXIPProto = true
	want.UpdateCheck = false
	want.ListenAddrTLS = ":8443"
	want.CertFile = "/etc/radio-api/cert.pem"
	want.KeyFile = "/etc/radio-api/key.pem"
	want.FooterHTML = `<a href="https://example.org/#imprint">Imprint &amp; 100% privacy</a>`
	want.ListenAddrDNS = ":53"
	want.DNSRadioAddr = "radio.example.org, 192.0.2.7, 2001:db8::7"
	want.DNSUpstream = "[2001:db8::53]:5353"
	want.DNSTimeServer = "ntp.example.org"
	want.DNSEnableUpdate = true
	want.ImageCache = "/var/cache/radio-api/images"

	got, err := Load(writeINI(t, want.INI()))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("Load(INI()) = %+v, want %+v", got, want)
	}
}

func writeDefaultFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "radio-api.ini")
	if _, err := WriteDefault(path); err != nil {
		t.Fatal(err)
	}
	return path
}
