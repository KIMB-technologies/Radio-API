package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"time"

	"gopkg.in/ini.v1"
)

// Config holds the app settings. Environment variables override INI values.
type Config struct {
	ListenAddr      string
	LogFile         string
	AllowedDomain   string
	CacheExpire     time.Duration
	TrustXIPProto   bool
	AllowRegister   bool
	ProxyLocalRange bool
	DBFile          string
	AdminUser       string
	AdminPW         string
	TokenExpire     time.Duration
}

// Defaults returns the settings used when a key is set neither in the INI file nor in the environment.
// ALLOWED_DOMAIN and ADMIN_USER have no default here: Load requires the first, and the admin is optional.
// WriteDefault takes these values for a new config file.
func Defaults() Config {
	return Config{
		ListenAddr:      ":8080",
		LogFile:         "stdout",
		CacheExpire:     1200 * time.Second, // as in the legacy env.json
		TrustXIPProto:   false,
		AllowRegister:   true,
		ProxyLocalRange: false,
		DBFile:          "radio-api.db",
		TokenExpire:     2 * time.Hour,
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
		LogFile:       str("LOG_FILE", def.LogFile),
		AllowedDomain: str("ALLOWED_DOMAIN", ""),
		DBFile:        str("DB_FILE", def.DBFile),
		AdminUser:     str("ADMIN_USER", ""),
		AdminPW:       str("ADMIN_PW", ""),
	}
	if cfg.AllowedDomain == "" {
		return Config{}, errors.New("ALLOWED_DOMAIN is required")
	}
	if cfg.CacheExpire, err = duration("CACHE_EXPIRE", def.CacheExpire); err != nil {
		return Config{}, err
	}
	if get("TRUST_X_REAL_IP") != "" {
		return Config{}, errors.New("TRUST_X_REAL_IP was renamed to TRUST_X_IP_PROTO, which also covers X-Forwarded-Proto")
	}
	if cfg.TrustXIPProto, err = boolean("TRUST_X_IP_PROTO", def.TrustXIPProto); err != nil {
		return Config{}, err
	}
	if cfg.AllowRegister, err = boolean("ALLOW_REGISTER", def.AllowRegister); err != nil {
		return Config{}, err
	}
	if cfg.ProxyLocalRange, err = boolean("PROXY_LOCAL_RANGE", def.ProxyLocalRange); err != nil {
		return Config{}, err
	}
	if cfg.TokenExpire, err = duration("TOKEN_EXPIRE", def.TokenExpire); err != nil {
		return Config{}, err
	}
	if cfg.TokenExpire == 0 {
		return Config{}, errors.New("TOKEN_EXPIRE: must be greater than zero")
	}
	return cfg, nil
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
