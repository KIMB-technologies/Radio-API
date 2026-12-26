package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"LISTEN_ADDR", "LISTEN_ADDR_TLS", "CERT_FILE", "KEY_FILE", "LOG_FILE", "ALLOWED_DOMAIN", "CACHE_EXPIRE", "IMAGE_CACHE", "STREAM_JSON", "TRUST_X_IP_PROTO", "TRUST_X_REAL_IP", "ALLOW_REGISTER", "PROXY_LOCAL_RANGE", "DB_FILE", "ADMIN_USER", "ADMIN_PW", "TOKEN_EXPIRE", "UPDATE_CHECK", "LISTEN_ADDR_DNS", "DNS_RADIO_ADDR", "DNS_UPSTREAM", "DNS_TIME_SERVER", "DNS_ENABLE_UPDATE", "FOOTER_HTML"} {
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

func TestTLSSettings(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")

	cfg, err := Load(path)
	if err != nil || cfg.TLSEnabled() || cfg.CertFile != SelfSigned || cfg.KeyFile != SelfSigned {
		t.Fatalf("defaults = %+v, err = %v; want HTTPS off with self certificates", cfg, err)
	}

	// The example config quotes its values; the quotes must not end up in the value.
	cfg, err = Load(writeINI(t, "ALLOWED_DOMAIN = all\nLISTEN_ADDR_TLS = \":8443\"\nCERT_FILE = \"self\"\nKEY_FILE = \"self\"\n"))
	if err != nil || cfg.ListenAddrTLS != ":8443" || !cfg.TLSEnabled() {
		t.Errorf("quoted LISTEN_ADDR_TLS = %q, err = %v; want :8443", cfg.ListenAddrTLS, err)
	}
	cfg, err = Load(writeINI(t, "ALLOWED_DOMAIN = all\nLISTEN_ADDR_TLS = \"OFF\"\n"))
	if err != nil || cfg.TLSEnabled() {
		t.Errorf("LISTEN_ADDR_TLS = OFF: TLSEnabled = %v, err = %v; want off", cfg.TLSEnabled(), err)
	}

	t.Setenv("LISTEN_ADDR_TLS", "127.0.0.1:8443")
	t.Setenv("CERT_FILE", "/etc/radio-api/cert.pem")
	t.Setenv("KEY_FILE", "/etc/radio-api/key.pem")
	cfg, err = Load(path)
	if err != nil || cfg.ListenAddrTLS != "127.0.0.1:8443" || cfg.CertFile != "/etc/radio-api/cert.pem" || cfg.KeyFile != "/etc/radio-api/key.pem" {
		t.Errorf("environment TLS settings = %+v, err = %v", cfg, err)
	}
}

func TestTLSSettingsRejected(t *testing.T) {
	clearEnv(t)
	cases := map[string]string{
		"bare port":           "LISTEN_ADDR_TLS = 8443\n",
		"non-numeric port":    "LISTEN_ADDR_TLS = :https\n",
		"port out of range":   "LISTEN_ADDR_TLS = :70000\n",
		"same port as HTTP":   "LISTEN_ADDR_TLS = :8080\n",
		"certificate, no key": "LISTEN_ADDR_TLS = :8443\nCERT_FILE = /etc/radio-api/cert.pem\n",
		"key, no certificate": "LISTEN_ADDR_TLS = :8443\nKEY_FILE = /etc/radio-api/key.pem\n",
	}
	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeINI(t, "ALLOWED_DOMAIN = all\n"+extra)); err == nil {
				t.Errorf("%q accepted", extra)
			}
		})
	}
}

func TestTLSIgnoresBadFilesWhileOff(t *testing.T) {
	clearEnv(t)
	// With HTTPS off, the certificate settings are not used and are not checked.
	if _, err := Load(writeINI(t, "ALLOWED_DOMAIN = all\nCERT_FILE = /etc/radio-api/cert.pem\n")); err != nil {
		t.Errorf("CERT_FILE alone with HTTPS off: %v", err)
	}
}

func TestImageCache(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")

	cfg, err := Load(path)
	if err != nil || cfg.ImageCache != "off" {
		t.Fatalf("default ImageCache = %q, err = %v; want off", cfg.ImageCache, err)
	}
	t.Setenv("IMAGE_CACHE", "/srv/logos")
	cfg, err = Load(path)
	if err != nil || cfg.ImageCache != "/srv/logos" {
		t.Errorf("ImageCache = %q, err = %v; want /srv/logos from environment", cfg.ImageCache, err)
	}
}

func TestStreamJSON(t *testing.T) {
	clearEnv(t)
	path := writeINI(t, "ALLOWED_DOMAIN = all\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StreamJSON != "off" {
		t.Errorf("default StreamJSON = %q, want off", cfg.StreamJSON)
	}

	t.Setenv("STREAM_JSON", "off")
	cfg, err = Load(path)
	if err != nil || cfg.StreamJSON != "off" {
		t.Errorf("STREAM_JSON off: got %q, %v; want off", cfg.StreamJSON, err)
	}

	t.Setenv("STREAM_JSON", "https://example.org/streams.json")
	cfg, err = Load(path)
	if err != nil || cfg.StreamJSON != "https://example.org/streams.json" {
		t.Errorf("URL: got %q, %v", cfg.StreamJSON, err)
	}

	for _, value := range []string{"example.org/streams.json", "ftp://example.org/s.json", "http://", "maybe"} {
		t.Setenv("STREAM_JSON", value)
		if _, err := Load(path); err == nil {
			t.Errorf("STREAM_JSON %q: no error", value)
		}
	}
}

func TestINIHasStreamJSON(t *testing.T) {
	cfg := Defaults()
	cfg.StreamJSON = "https://example.org/streams.json"
	if !strings.Contains(cfg.INI(), "STREAM_JSON = https://example.org/streams.json\n") {
		t.Errorf("INI does not write STREAM_JSON:\n%s", cfg.INI())
	}
}

func TestDNSSettings(t *testing.T) {
	clearEnv(t)
	cfg, err := Load(writeINI(t, "ALLOWED_DOMAIN = all\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DNSEnabled() || cfg.DNSUpstream != "8.8.8.8" || cfg.DNSTimeServer != "ntp0.fau.de" || cfg.DNSEnableUpdate {
		t.Errorf("unexpected defaults: %+v", cfg)
	}

	cfg, err = Load(writeINI(t, "ALLOWED_DOMAIN = all\nLISTEN_ADDR_DNS = :53\nDNS_RADIO_ADDR = radio.example.org, 192.0.2.7\nDNS_ENABLE_UPDATE = true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.DNSEnabled() || cfg.DNSRadioAddr != "radio.example.org, 192.0.2.7" || !cfg.DNSEnableUpdate {
		t.Errorf("unexpected config: %+v", cfg)
	}

	for _, content := range []string{
		"LISTEN_ADDR_DNS = :53", // without DNS_RADIO_ADDR
		"LISTEN_ADDR_DNS = 53\nDNS_RADIO_ADDR = 192.0.2.7",
		"LISTEN_ADDR_DNS = :dns\nDNS_RADIO_ADDR = 192.0.2.7",
		"DNS_ENABLE_UPDATE = maybe",
	} {
		if _, err := Load(writeINI(t, "ALLOWED_DOMAIN = all\n"+content+"\n")); err == nil {
			t.Errorf("%q was accepted", content)
		}
	}
}
