package auth

import (
	"strings"
	"testing"
)

func TestPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$600000$") {
		t.Errorf("unexpected hash format: %q", hash)
	}
	if !VerifyPassword("correct horse", hash) {
		t.Error("right password rejected")
	}
	if VerifyPassword("wrong horse", hash) {
		t.Error("wrong password accepted")
	}
}

func TestPasswordHashesAreSalted(t *testing.T) {
	a, _ := HashPassword("same")
	b, _ := HashPassword("same")
	if a == b {
		t.Error("two hashes of the same password are equal; salt is missing")
	}
}

func TestVerifyPasswordRejectsMalformedHashes(t *testing.T) {
	for _, bad := range []string{
		"",
		"plain",
		"md5$1$AAAA$AAAA",
		"pbkdf2-sha256$0$AAAA$AAAA",
		"pbkdf2-sha256$x$AAAA$AAAA",
		"pbkdf2-sha256$1$!!$AAAA",
		"pbkdf2-sha256$1$AAAA$",
	} {
		if VerifyPassword("anything", bad) {
			t.Errorf("VerifyPassword accepted malformed hash %q", bad)
		}
	}
}

func TestNewTokenAndHash(t *testing.T) {
	a, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewToken()
	if a == b || len(a) < 40 {
		t.Errorf("tokens look weak: %q, %q", a, b)
	}
	if strings.ContainsAny(a, "+/=") {
		t.Errorf("token %q is not base64url without padding", a)
	}
	if HashToken(a) == a || HashToken(a) != HashToken(a) {
		t.Error("HashToken must be deterministic and differ from the token")
	}
	if len(HashToken(a)) != 64 {
		t.Errorf("hash length = %d, want 64 hex digits", len(HashToken(a)))
	}
}
