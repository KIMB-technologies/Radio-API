package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSetAllowedDomain(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rd, err := s.CreateRadio(ctx, Radio{MAC: ptr("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")})
	if err != nil {
		t.Fatal(err)
	}
	if rd.AllowedDomain != nil {
		t.Fatalf("new radio has the limit %q", *rd.AllowedDomain)
	}
	stored := func() string {
		t.Helper()
		got, err := s.GetRadio(ctx, rd.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.AllowedDomain == nil {
			return "NULL"
		}
		return *got.AllowedDomain
	}

	if _, err := s.SetAllowedDomain(ctx, rd.ID, ptr("Home.example,192.0.2.7/24")); err != nil {
		t.Fatal(err)
	}
	const want = "home.example, 192.0.2.0/24"
	if got := stored(); got != want {
		t.Errorf("stored %q, want %q", got, want)
	}
	for _, list := range []string{"", "192.0.2.300", "no domain", strings.Repeat("192.0.2.1,", maxAllowedEntries) + "::1,::2,::3,::4,::5,::6,::7,::8,::9,::a"} {
		if _, err := s.SetAllowedDomain(ctx, rd.ID, &list); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: err = %v, want ErrInvalid", list, err)
		}
	}
	if got := stored(); got != want {
		t.Errorf("a wrong list changed the stored one to %q", got)
	}
	if _, err := s.SetAllowedDomain(ctx, rd.ID, ptr("all")); err != nil || stored() != "NULL" {
		t.Errorf("all: err %v, stored %q, want NULL", err, stored())
	}
	if _, err := s.SetAllowedDomain(ctx, 99, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown radio: err = %v, want ErrNotFound", err)
	}
}

// TestOwnerChangeRemovesAllowedDomain checks that the networks of the old user do not lock out the radio of the next
// one. An update with the same user keeps them.
func TestOwnerChangeRemovesAllowedDomain(t *testing.T) {
	s, a, b, one, two := mergedRadios(t)
	ctx := context.Background()
	for _, rd := range []Radio{one, two} {
		if _, err := s.SetAllowedDomain(ctx, rd.ID, ptr("192.0.2.7")); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.UpdateRadio(ctx, one.ID, Radio{UserID: &a.ID, MAC: one.MAC}); err != nil || got.AllowedDomain == nil {
		t.Errorf("same user: %v, %v, want the networks kept", got.AllowedDomain, err)
	}
	if got, err := s.UpdateRadio(ctx, one.ID, Radio{UserID: &b.ID, MAC: one.MAC}); err != nil || got.AllowedDomain != nil {
		t.Errorf("new user: %v, %v, want no networks", got.AllowedDomain, err)
	}
	if err := s.UnclaimRadio(ctx, two.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetRadio(ctx, two.ID); err != nil || got.AllowedDomain != nil {
		t.Errorf("unclaimed: %v, %v, want no networks", got.AllowedDomain, err)
	}
}
