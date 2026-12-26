package config

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultAdminUser is the admin account created in a generated config file.
const DefaultAdminUser = "gopher"

// envKeys lists the setting names that Load also reads from the environment.
var envKeys = []string{"LISTEN_ADDR", "LISTEN_ADDR_TLS", "CERT_FILE", "KEY_FILE", "LOG_FILE", "ALLOWED_DOMAIN", "CACHE_EXPIRE", "IMAGE_CACHE", "STREAM_JSON", "TRUST_X_IP_PROTO", "ALLOW_REGISTER", "PROXY_LOCAL_RANGE", "DB_FILE", "ADMIN_USER", "ADMIN_PW", "TOKEN_EXPIRE", "UPDATE_CHECK", "LISTEN_ADDR_DNS", "DNS_RADIO_ADDR", "DNS_UPSTREAM", "DNS_TIME_SERVER", "DNS_ENABLE_UPDATE", "FOOTER_HTML"}

// INI returns the config file text for c: every key with its value, in the format Load reads.
func (c Config) INI() string {
	entries := []struct{ comment, key, value string }{
		{"Address the app listens on for HTTP", "LISTEN_ADDR", c.ListenAddr},
		{"Address for HTTPS, e.g. :8443, or 'off' (use a reverse proxy for TLS instead)", "LISTEN_ADDR_TLS", c.ListenAddrTLS},
		{"Certificate file for HTTPS, or 'self' for a self-signed certificate generated in memory on each start", "CERT_FILE", c.CertFile},
		{"Key file for HTTPS, or 'self' (must be 'self' together with CERT_FILE)", "KEY_FILE", c.KeyFile},
		{"Log file for requests: a path, 'stdout' or 'stderr'", "LOG_FILE", c.LogFile},
		{"\"all\", or a comma-separated list of who may use the app: domains (their resolved IPs), IP addresses and ranges, e.g. home.example.org, 192.0.2.7, 2001:db8::/48", "ALLOWED_DOMAIN", c.AllowedDomain},
		{"Cache lifetime in seconds or as a Go duration (e.g. 20m)", "CACHE_EXPIRE", formatDuration(c.CacheExpire)},
		{"Read the client IP from X-Real-IP and the scheme (http or https) from X-Forwarded-Proto (only behind a trusted reverse proxy)", "TRUST_X_IP_PROTO", strconv.FormatBool(c.TrustXIPProto)},
		{"Allow users to register themselves", "ALLOW_REGISTER", strconv.FormatBool(c.AllowRegister)},
		{"Allow the URLs set in the app (streams, podcast feeds, Nextcloud shares, logos, Radio-Browser) to reach local and private addresses; STREAM_JSON is not affected", "PROXY_LOCAL_RANGE", strconv.FormatBool(c.ProxyLocalRange)},
		{"SQLite database file", "DB_FILE", c.DBFile},
		{"Initial admin account; it is created on start, or its password is reset to ADMIN_PW", "ADMIN_USER", c.AdminUser},
		{"Password of the initial admin account", "ADMIN_PW", c.AdminPW},
		{"Logo cache: 'off', or a directory where logos are downloaded once and served as 256x256 PNG (full build only)", "IMAGE_CACHE", c.ImageCache},
		{"JSON list of own streams (IDs 1 to 999) as an http(s) URL, or 'off'; see README", "STREAM_JSON", c.StreamJSON},
		{"Lifetime of login tokens as a Go duration (e.g. 2h)", "TOKEN_EXPIRE", formatDuration(c.TokenExpire)},
		{"Look on GitHub every three days whether a newer release exists, and tell the admins in /app/", "UPDATE_CHECK", strconv.FormatBool(c.UpdateCheck)},
		{"DNS server for the radios (full build only), over UDP and TCP: an address, e.g. :53, or 'off'; it leads the radios to Radio-API, see README", "LISTEN_ADDR_DNS", c.ListenAddrDNS},
		{"Where the DNS server sends the radios: domains, IPv4 and IPv6 addresses of Radio-API, separated by commas; required with LISTEN_ADDR_DNS", "DNS_RADIO_ADDR", c.DNSRadioAddr},
		{"Resolver the DNS server asks for all other names: an IP address, with an optional port", "DNS_UPSTREAM", c.DNSUpstream},
		{"Time server (NTP) the DNS server gives to the radios", "DNS_TIME_SERVER", c.DNSTimeServer},
		{"Let the radios reach the update servers of their manufacturer", "DNS_ENABLE_UPDATE", strconv.FormatBool(c.DNSEnableUpdate)},
		{"HTML added to the footer of /app/, e.g. a link to an imprint; write it between backticks: `<a href=\"https://example.org/imprint\">Imprint</a>`", "FOOTER_HTML", quoteINI(c.FooterHTML)},
	}
	var b strings.Builder
	b.WriteString("# Radio-API configuration, written on first start.\n")
	b.WriteString("# Environment variables with the same names override these values.\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "\n# %s\n%s = %s\n", e.comment, e.key, e.value)
	}
	return b.String()
}

// formatDuration writes d in the largest whole unit (20m, 2h), so parseDuration reads it back.
func formatDuration(d time.Duration) string {
	switch {
	case d > 0 && d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d > 0 && d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	default:
		return d.String()
	}
}

// quoteINI puts a value that is not empty between backticks, so that the characters # and ; do not end it.
// A backtick in the HTML itself is written as its character reference.
func quoteINI(value string) string {
	if value == "" {
		return ""
	}
	return "`" + strings.ReplaceAll(value, "`", "&#96;") + "`"
}

// envOverrides returns the setting names that are set to a non-empty value in the environment.
func envOverrides() []string {
	var set []string
	for _, key := range envKeys {
		if v, ok := os.LookupEnv(key); ok && v != "" {
			set = append(set, key)
		}
	}
	return set
}

// WriteDefault writes the default config to path: every key with its value from Defaults, ALLOWED_DOMAIN
// "all", and a random password for the admin account DefaultAdminUser. It returns true if it wrote the file.
// Nothing is written if a setting is set in the environment (the environment is then the config) or if path
// exists. The file holds the password, so it is only readable by its owner.
func WriteDefault(path string) (bool, error) {
	if len(envOverrides()) > 0 {
		return false, nil
	}
	password, err := randomPassword()
	if err != nil {
		return false, fmt.Errorf("generate admin password: %w", err)
	}
	cfg := Defaults()
	cfg.AllowedDomain = "all"
	cfg.AdminUser = DefaultAdminUser
	cfg.AdminPW = password

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := file.WriteString(cfg.INI()); err != nil {
		file.Close()
		return false, err
	}
	return true, file.Close()
}

// randomPassword returns 18 random bytes as URL-safe base64, which needs no quoting in the INI file.
func randomPassword() (string, error) {
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
