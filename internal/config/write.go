package config

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// DefaultAdminUser is the admin account created in a generated config file.
const DefaultAdminUser = "gopher"

// generatedINI holds every key with its default value. The single %s is the random admin password.
const generatedINI = `# Radio-API configuration, written on first start.
# Environment variables with the same names override these values.

# Address the app listens on
LISTEN_ADDR = :8080

# Directory for requests.log
LOG_DIR = logs

# "all", or a comma-separated list of domains whose resolved IPs may use the app
ALLOWED_DOMAIN = all

# Cache lifetime in seconds or as a Go duration (e.g. 20m)
CACHE_EXPIRE = 1200

# Read the client IP from X-Real-IP (only behind a trusted reverse proxy)
TRUST_X_REAL_IP = false

# Allow users to register themselves
ALLOW_REGISTER = true

# Allow radio stream proxies to reach local and private addresses
PROXY_LOCAL_RANGE = false

# SQLite database file
DB_FILE = radio-api.db

# Initial admin account. It is created on start, or its password is reset to ADMIN_PW.
ADMIN_USER = gopher
ADMIN_PW = %s

# Lifetime of login tokens as a Go duration (e.g. 2h)
TOKEN_EXPIRE = 2h
`

// WriteDefault writes a config file at path with all keys at their default values and a random admin password.
// It returns false and changes nothing if the file already exists. The file is only readable by its owner, as it holds the password.
func WriteDefault(path string) (bool, error) {
	password, err := randomPassword()
	if err != nil {
		return false, fmt.Errorf("generate admin password: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := fmt.Fprintf(file, generatedINI, password); err != nil {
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
