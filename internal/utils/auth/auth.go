// Package auth hashes passwords with PBKDF2-SHA256 and creates and hashes login tokens.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"runtime"
	"strconv"
	"strings"
)

const (
	hashScheme = "pbkdf2-sha256"
	saltLen    = 16
	keyLen     = 32
	tokenLen   = 32
)

// hashing has a place for each password hash that runs at once: half of the CPUs, so that many logins at the same
// time leave the others for the radios. More hashes wait for their turn.
var hashing = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))

// derive returns the PBKDF2 key of a password.
func derive(password string, salt []byte, iter, length int) ([]byte, error) {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return pbkdf2.Key(sha256.New, password, salt, iter, length)
}

// iterations is the PBKDF2 work factor of new hashes. Existing hashes keep the count stored in them.
var iterations = 600000

// SetTestIterations lowers the work factor of new hashes, so tests that log in often run fast.
// Only for tests; it must not be called while hashes are made concurrently.
func SetTestIterations(n int) {
	iterations = n
}

// HashPassword returns a salted hash of password in the form pbkdf2-sha256$<iterations>$<salt>$<key>.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("password salt: %w", err)
	}
	key, err := derive(password, salt, iterations, keyLen)
	if err != nil {
		return "", fmt.Errorf("password hash: %w", err)
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("%s$%d$%s$%s", hashScheme, iterations, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

// VerifyPassword reports whether password matches a hash made by HashPassword. Malformed hashes never match.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != hashScheme {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}
	want, err := enc.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	key, err := derive(password, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(key, want) == 1
}

// NewToken returns a random login token that is sent to the client. Only HashToken of it is stored.
func NewToken() (string, error) {
	b := make([]byte, tokenLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken returns the value stored in the database for a token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
