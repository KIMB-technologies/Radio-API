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
	LogDir          string
	AllowedDomain   string
	CacheExpire     time.Duration
	TrustXRealIP    bool
	AllowRegister   bool
	ProxyLocalRange bool
	DBFile          string
	AdminUser       string
	AdminPW         string
	TokenExpire     time.Duration
}

const (
	defaultListenAddr  = ":8080"
	defaultLogDir      = "logs"
	defaultCacheExpire = "1200" // seconds, as in the legacy env.json
	defaultDBFile      = "radio-api.db"
	defaultTokenExpire = "2h"
)

// Load reads the INI file at path (a missing file is allowed), then applies environment overrides.
func Load(path string) (Config, error) {
	file, err := readINI(path)
	if err != nil {
		return Config{}, err
	}
	get := func(key, fallback string) string {
		if v, ok := os.LookupEnv(key); ok && v != "" {
			return v
		}
		if v := file.Section("").Key(key).String(); v != "" {
			return v
		}
		return fallback
	}

	cfg := Config{
		ListenAddr:    get("LISTEN_ADDR", defaultListenAddr),
		LogDir:        get("LOG_DIR", defaultLogDir),
		AllowedDomain: get("ALLOWED_DOMAIN", ""),
		DBFile:        get("DB_FILE", defaultDBFile),
		AdminUser:     get("ADMIN_USER", ""),
		AdminPW:       get("ADMIN_PW", ""),
	}
	if cfg.AllowedDomain == "" {
		return Config{}, errors.New("ALLOWED_DOMAIN is required")
	}
	cfg.CacheExpire, err = parseDuration(get("CACHE_EXPIRE", defaultCacheExpire))
	if err != nil {
		return Config{}, fmt.Errorf("CACHE_EXPIRE: %w", err)
	}
	cfg.TrustXRealIP, err = strconv.ParseBool(get("TRUST_X_REAL_IP", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("TRUST_X_REAL_IP: %w", err)
	}
	cfg.AllowRegister, err = strconv.ParseBool(get("ALLOW_REGISTER", "true"))
	if err != nil {
		return Config{}, fmt.Errorf("ALLOW_REGISTER: %w", err)
	}
	cfg.ProxyLocalRange, err = strconv.ParseBool(get("PROXY_LOCAL_RANGE", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("PROXY_LOCAL_RANGE: %w", err)
	}
	cfg.TokenExpire, err = parseDuration(get("TOKEN_EXPIRE", defaultTokenExpire))
	if err != nil {
		return Config{}, fmt.Errorf("TOKEN_EXPIRE: %w", err)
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
