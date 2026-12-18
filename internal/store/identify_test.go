package store

import (
	"context"
	"errors"
	"testing"
)

func TestRegisterByMACLeavesRIDNull(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	mac := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	rd, err := s.RegisterRadio(ctx, &mac, nil)
	if err != nil {
		t.Fatalf("RegisterRadio: %v", err)
	}
	if rd.MAC == nil || *rd.MAC != mac {
		t.Fatalf("MAC = %v, want %s", rd.MAC, mac)
	}
	if rd.RID != nil {
		t.Fatalf("RID = %v, want NULL", *rd.RID)
	}

	again, err := s.RegisterRadio(ctx, &mac, nil)
	if err != nil {
		t.Fatalf("second RegisterRadio: %v", err)
	}
	if again.ID != rd.ID {
		t.Fatalf("second registration returned radio %d, want %d", again.ID, rd.ID)
	}
}

func TestRegisterByRIDLeavesMACNull(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rid := "NAJJG59PI2T0K1L7L5Y8"

	rd, err := s.RegisterRadio(ctx, nil, &rid)
	if err != nil {
		t.Fatalf("RegisterRadio: %v", err)
	}
	if rd.RID == nil || *rd.RID != rid {
		t.Fatalf("RID = %v, want %s", rd.RID, rid)
	}
	if rd.MAC != nil {
		t.Fatalf("MAC = %v, want NULL", *rd.MAC)
	}
	stored, err := s.RadioByRID(ctx, rid)
	if err != nil || stored.ID != rd.ID {
		t.Fatalf("stored radio = %+v, err %v", stored, err)
	}
}

func TestRegisterDoesNotCompleteLegacyRadio(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	mac := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	created, err := s.CreateRadio(ctx, Radio{MAC: &mac})
	if err != nil {
		t.Fatalf("CreateRadio: %v", err)
	}

	rd, err := s.RegisterRadio(ctx, &mac, nil)
	if err != nil {
		t.Fatalf("RegisterRadio: %v", err)
	}
	if rd.ID != created.ID || rd.RID != nil {
		t.Fatalf("registered radio = %+v, want radio %d without RID", rd, created.ID)
	}
}

// Radios registered by MAC and by R-ID leave the other identifier NULL. UNIQUE constraints must allow
// many NULLs, otherwise the second radio of either kind would fail.
func TestNullIdentifiersDoNotCollide(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	macs := []string{"cccccccccccccccccccccccccccccccc", "dddddddddddddddddddddddddddddddd"}
	rids := []string{"ABCDEFGHIJ0123456789", "KLMNOPQRST0123456789"}

	for _, mac := range macs {
		if _, err := s.RegisterRadio(ctx, &mac, nil); err != nil {
			t.Fatalf("RegisterRadio(MAC %s): %v", mac, err)
		}
	}
	for _, rid := range rids {
		if _, err := s.RegisterRadio(ctx, nil, &rid); err != nil {
			t.Fatalf("RegisterRadio(RID %s): %v", rid, err)
		}
	}
	if got := countNull(t, s, "mac"); got != 2 {
		t.Errorf("radios without MAC = %d, want 2", got)
	}
	if got := countNull(t, s, "r_id"); got != 2 {
		t.Errorf("radios without RID = %d, want 2", got)
	}
}

// countNull returns the number of radios whose column is NULL.
func countNull(t *testing.T, s *Store, column string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM radios WHERE ` + column + ` IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRegisterRequiresExactlyOneIdentifier(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	mac := "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	rid := "ABCDEFGHIJ0123456789"

	if _, err := s.RegisterRadio(ctx, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("no identifier: err = %v, want ErrInvalid", err)
	}
	if _, err := s.RegisterRadio(ctx, &mac, &rid); !errors.Is(err, ErrInvalid) {
		t.Errorf("both identifiers: err = %v, want ErrInvalid", err)
	}
}
