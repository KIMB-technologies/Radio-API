package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/ini.v1"
)

// Config holds the app settings. Environment variables override INI values.
type Config struct {
	ListenAddr      string
	ListenAddrTLS   string // "off", or the address of the HTTPS listener
	CertFile        string // "self", or the certificate file of the HTTPS listener
	KeyFile         string // "self", or the key file of the HTTPS listener
	LogFile         string
	AllowedDomain   string
	CacheExpire     time.Duration
	TrustXIPProto   bool
	AllowRegister   bool
	ProxyLocalRange bool
	UpdateCheck     bool   // look on GitHub for a newer release
	ImageCache      string // "off", or the directory of the logo cache
	StreamJSON      string // "off", or the URL of the JSON list of own streams (IDs 1 to 999)
	DBFile          string
	AdminUser       string
	AdminPW         string
	TokenExpire     time.Duration
	ListenAddrDNS   string // "off", or the address of the DNS server
	DNSRadioAddr    string // domains and IP addresses the DNS server gives for the radio domains
	DNSUpstream     string // resolver for all other names
	DNSTimeServer   string // what the DNS server gives for the time servers of the radios
	DNSEnableUpdate bool   // give the real address of the update servers of the radios
	FooterHTML      string // HTML shown as it is in the footer of the Web UI, or empty
}

// TLSOff is the LISTEN_ADDR_TLS value that turns the HTTPS listener off.
const TLSOff = "off"

// DNSOff is the LISTEN_ADDR_DNS value that turns the DNS server off.
const DNSOff = "off"

// StreamJSONOff is the STREAM_JSON value that turns the own streams off.
const StreamJSONOff = "off"

// ImageCacheOff is the IMAGE_CACHE value that turns the logo cache off.
const ImageCacheOff = "off"

// SelfSigned is the CERT_FILE and KEY_FILE value that makes the app generate its own certificate in memory.
const SelfSigned = "self"

// Defaults returns the settings used when a key is set neither in the INI file nor in the environment.
// ALLOWED_DOMAIN and ADMIN_USER have no default here: Load requires the first, and the admin is optional.
// WriteDefault takes these values for a new config file.
func Defaults() Config {
	return Config{
		ListenAddr:      ":8080",
		ListenAddrTLS:   TLSOff,
		CertFile:        SelfSigned,
		KeyFile:         SelfSigned,
		LogFile:         "stdout",
		CacheExpire:     1200 * time.Second, // as in the legacy env.json
		TrustXIPProto:   false,
		AllowRegister:   true,
		ProxyLocalRange: false,
		UpdateCheck:     true,
		ImageCache:      "off",
		StreamJSON:      StreamJSONOff,
		DBFile:          "radio-api.db",
		TokenExpire:     2 * time.Hour,
		ListenAddrDNS:   DNSOff,
		DNSUpstream:     "8.8.8.8",     // as in Radio-DNS
		DNSTimeServer:   "ntp0.fau.de", // as in Radio-DNS
	}
}

// Load reads the INI file at path (a missing file is allowed), then applies environment overrides.
func Load(path string) (Config, error) {
	file, err := readINI(path)
	if err != nil {
		return Config{}, err
	}
	// get returns the environment value, else the INI value, else "".
	get := func(key string) string {
		if v, ok := os.LookupEnv(key); ok && v != "" {
			return v
		}
		return file.Section("").Key(key).String()
	}
	str := func(key, fallback string) string {
		if v := get(key); v != "" {
			return v
		}
		return fallback
	}
	boolean := func(key string, fallback bool) (bool, error) {
		v := get(key)
		if v == "" {
			return fallback, nil
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			return false, fmt.Errorf("%s: %w", key, err)
		}
		return b, nil
	}
	duration := func(key string, fallback time.Duration) (time.Duration, error) {
		v := get(key)
		if v == "" {
			return fallback, nil
		}
		d, err := parseDuration(v)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", key, err)
		}
		return d, nil
	}

	def := Defaults()
	cfg := Config{
		ListenAddr:    str("LISTEN_ADDR", def.ListenAddr),
		ListenAddrTLS: str("LISTEN_ADDR_TLS", def.ListenAddrTLS),
		CertFile:      str("CERT_FILE", def.CertFile),
		KeyFile:       str("KEY_FILE", def.KeyFile),
		LogFile:       str("LOG_FILE", def.LogFile),
		AllowedDomain: str("ALLOWED_DOMAIN", ""),
		DBFile:        str("DB_FILE", def.DBFile),
		AdminUser:     str("ADMIN_USER", ""),
		AdminPW:       str("ADMIN_PW", ""),
		FooterHTML:    str("FOOTER_HTML", ""),
		ListenAddrDNS: str("LISTEN_ADDR_DNS", def.ListenAddrDNS),
		DNSRadioAddr:  str("DNS_RADIO_ADDR", ""),
		DNSUpstream:   str("DNS_UPSTREAM", def.DNSUpstream),
		DNSTimeServer: str("DNS_TIME_SERVER", def.DNSTimeServer),
	}
	if cfg.AllowedDomain == "" {
		return Config{}, errors.New("ALLOWED_DOMAIN is required")
	}
	if cfg.CacheExpire, err = duration("CACHE_EXPIRE", def.CacheExpire); err != nil {
		return Config{}, err
	}
	if cfg.TrustXIPProto, err = boolean("TRUST_X_IP_PROTO", def.TrustXIPProto); err != nil {
		return Config{}, err
	}
	if cfg.AllowRegister, err = boolean("ALLOW_REGISTER", def.AllowRegister); err != nil {
		return Config{}, err
	}
	cfg.ImageCache = str("IMAGE_CACHE", def.ImageCache)
	if cfg.StreamJSON, err = streamJSON(str("STREAM_JSON", def.StreamJSON)); err != nil {
		return Config{}, err
	}
	if cfg.ProxyLocalRange, err = boolean("PROXY_LOCAL_RANGE", def.ProxyLocalRange); err != nil {
		return Config{}, err
	}
	if cfg.UpdateCheck, err = boolean("UPDATE_CHECK", def.UpdateCheck); err != nil {
		return Config{}, err
	}
	if cfg.TokenExpire, err = duration("TOKEN_EXPIRE", def.TokenExpire); err != nil {
		return Config{}, err
	}
	if cfg.TokenExpire == 0 {
		return Config{}, errors.New("TOKEN_EXPIRE: must be greater than zero")
	}
	if cfg.DNSEnableUpdate, err = boolean("DNS_ENABLE_UPDATE", def.DNSEnableUpdate); err != nil {
		return Config{}, err
	}
	if err := checkTLS(cfg); err != nil {
		return Config{}, err
	}
	if err := checkDNS(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// streamJSON checks STREAM_JSON: "off" turns the own streams off,
// else the value is the absolute http or https URL of the JSON list. It returns "off" or the URL.
func streamJSON(value string) (string, error) {
	if value == StreamJSONOff {
		return StreamJSONOff, nil
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("STREAM_JSON: %q is not off or an http(s) URL", value)
	}
	return value, nil
}

// TLSEnabled reports whether the HTTPS listener is on (LISTEN_ADDR_TLS is not "off").
func (c Config) TLSEnabled() bool {
	return !strings.EqualFold(c.ListenAddrTLS, TLSOff)
}

// DNSEnabled reports whether the DNS server is on (LISTEN_ADDR_DNS is not "off").
func (c Config) DNSEnabled() bool {
	return !strings.EqualFold(c.ListenAddrDNS, DNSOff)
}

// checkDNS validates the address of the DNS server and that it knows where Radio-API is. The DNS server checks the
// other values when it is made.
func checkDNS(cfg Config) error {
	if !cfg.DNSEnabled() {
		return nil
	}
	if !validListenAddr(cfg.ListenAddrDNS) {
		return fmt.Errorf("LISTEN_ADDR_DNS: %q is not off or an address like :53 or 192.168.1.2:53", cfg.ListenAddrDNS)
	}
	if cfg.DNSRadioAddr == "" {
		return errors.New("DNS_RADIO_ADDR is required when LISTEN_ADDR_DNS is set")
	}
	return nil
}

// validListenAddr reports whether addr is a host:port address with a port number.
func validListenAddr(addr string) bool {
	_, port, err := net.SplitHostPort(addr)
	n, convErr := strconv.Atoi(port)
	return err == nil && convErr == nil && n >= 1 && n <= 65535
}

// checkTLS validates the HTTPS settings: LISTEN_ADDR_TLS is off or a host:port address that is not the plain
// listener, and CERT_FILE and KEY_FILE are both "self" or both a file. The files are read when the app starts.
func checkTLS(cfg Config) error {
	if !cfg.TLSEnabled() {
		return nil
	}
	if !validListenAddr(cfg.ListenAddrTLS) {
		return fmt.Errorf("LISTEN_ADDR_TLS: %q is not off or an address like :8443 or 127.0.0.1:8443", cfg.ListenAddrTLS)
	}
	_, port, _ := net.SplitHostPort(cfg.ListenAddrTLS)
	if _, httpPort, err := net.SplitHostPort(cfg.ListenAddr); err == nil && httpPort == port {
		return errors.New("LISTEN_ADDR_TLS and LISTEN_ADDR must use different ports")
	}
	if (cfg.CertFile == SelfSigned) != (cfg.KeyFile == SelfSigned) {
		return errors.New("CERT_FILE and KEY_FILE must both be \"self\", or both be files")
	}
	return nil
}

func readINI(path string) (*ini.File, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return ini.Empty(), nil
	}
	return ini.Load(path)
}

// parseDuration accepts plain seconds (e.g. "1200") or a Go duration (e.g. "20m").
func parseDuration(value string) (time.Duration, error) {
	var d time.Duration
	if secs, err := strconv.Atoi(value); err == nil {
		d = time.Duration(secs) * time.Second
	} else if d, err = time.ParseDuration(value); err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, errors.New("must not be negative")
	}
	return d, nil
}
