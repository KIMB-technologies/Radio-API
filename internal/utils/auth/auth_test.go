package auth

import (
	"errors"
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
	if ok, err := VerifyPassword("correct horse", hash); err != nil || !ok {
		t.Error("right password rejected")
	}
	if ok, err := VerifyPassword("wrong horse", hash); err != nil || ok {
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
		if ok, err := VerifyPassword("anything", bad); err != nil || ok {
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

// TestBusy: when all places are taken, a password is not checked, and nothing waits.
func TestBusy(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	for range cap(hashing) {
		hashing <- struct{}{}
	}
	_, hashErr := HashPassword("correct horse")
	ok, verifyErr := VerifyPassword("correct horse", hash)
	_, dummyErr := VerifyPassword("correct horse", DummyHash())
	for range cap(hashing) {
		<-hashing
	}
	if !errors.Is(hashErr, ErrBusy) || !errors.Is(verifyErr, ErrBusy) || !errors.Is(dummyErr, ErrBusy) || ok {
		t.Errorf("hash: %v, verify: %v, %v, dummy: %v; want ErrBusy", hashErr, ok, verifyErr, dummyErr)
	}
	if ok, err := VerifyPassword("correct horse", DummyHash()); ok || err != nil {
		t.Errorf("dummy hash: %v, %v; want false", ok, err)
	}
}
