package store

import (
	"context"
	"errors"
	"regexp"
	"testing"
)

// TestRadioTokenLifecycle checks that a new radio gets a utility token, that the token finds the radio, and that
// unclaiming the radio renews the token, so the old one finds nothing.
func TestRadioTokenLifecycle(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()

	rd, err := s.CreateRadio(ctx, Radio{MAC: ptr("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")})
	if err != nil {
		t.Fatalf("CreateRadio: %v", err)
	}
	if !radioTokenPattern.MatchString(rd.RadioToken) {
		t.Fatalf("token %q has the wrong form", rd.RadioToken)
	}
	got, err := s.RadioByToken(ctx, rd.RadioToken)
	if err != nil || got.ID != rd.ID {
		t.Fatalf("RadioByToken = %+v, %v; want radio %d", got, err, rd.ID)
	}

	if err := s.UnclaimRadio(ctx, rd.ID); err != nil {
		t.Fatalf("UnclaimRadio: %v", err)
	}
	if _, err := s.RadioByToken(ctx, rd.RadioToken); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old token after unclaim: err = %v, want ErrNotFound", err)
	}
	renewed, err := s.GetRadio(ctx, rd.ID)
	if err != nil {
		t.Fatalf("GetRadio: %v", err)
	}
	if renewed.RadioToken == rd.RadioToken || !radioTokenPattern.MatchString(renewed.RadioToken) {
		t.Fatalf("token after unclaim = %q, want a new one (old %q)", renewed.RadioToken, rd.RadioToken)
	}
	if _, err := s.RadioByToken(ctx, renewed.RadioToken); err != nil {
		t.Fatalf("new token: %v", err)
	}
}

// TestRadioByTokenFormat checks that a malformed token is not looked up at all.
func TestRadioByTokenFormat(t *testing.T) {
	s, _ := openTemp(t)
	for _, tok := range []string{"", "short", "aaaaaaaaaaaaaaaaaaaaaaaaaa", "AAAAAAAAAAAAAAAAAAAAAAAAAA!"} {
		if _, err := s.RadioByToken(context.Background(), tok); !errors.Is(err, ErrNotFound) {
			t.Errorf("RadioByToken(%q) err = %v, want ErrNotFound", tok, err)
		}
	}
}

// A new GUI code has 8 characters and starts with a letter; the 5 characters of the legacy codes stay valid.
func TestNewCodeForm(t *testing.T) {
	newForm := regexp.MustCompile(`^[A-Z][A-Z2-7]{7}$`)
	seen := map[string]bool{}
	for range 200 {
		c := newCode()
		if !newForm.MatchString(c) || !codePattern.MatchString(c) {
			t.Fatalf("newCode() = %q, want a letter and 7 base32 characters", c)
		}
		seen[c] = true
	}
	if len(seen) < 199 {
		t.Errorf("only %d different codes in 200", len(seen))
	}
	for _, legacy := range []string{"ZdsY0", "Zabcd", "Z2345"} {
		if !codePattern.MatchString(legacy) {
			t.Errorf("legacy code %q is not valid", legacy)
		}
	}
	for _, bad := range []string{"", "1abcd", "Zabc", "Zabcdefgh", "Z-abc", "Zäbcd"} {
		if codePattern.MatchString(bad) {
			t.Errorf("code %q is valid, want invalid", bad)
		}
	}
}
