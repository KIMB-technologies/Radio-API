package store

import (
	"context"
	"errors"
	"regexp"
	"testing"
)

var (
	ridShape = regexp.MustCompile(`^[0-9A-Z]{20}$`)
	macShape = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

func TestRegisterByMACGeneratesRID(t *testing.T) {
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
	if rd.RID == nil || !ridShape.MatchString(*rd.RID) {
		t.Fatalf("RID = %v, want 20 upper-case base36 characters", rd.RID)
	}

	again, err := s.RegisterRadio(ctx, &mac, nil)
	if err != nil {
		t.Fatalf("second RegisterRadio: %v", err)
	}
	if again.ID != rd.ID || *again.RID != *rd.RID {
		t.Fatalf("second registration returned radio %d with RID %s, want %d with %s", again.ID, *again.RID, rd.ID, *rd.RID)
	}
}

func TestRegisterByRIDGeneratesMAC(t *testing.T) {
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
	if rd.MAC == nil || !macShape.MatchString(*rd.MAC) {
		t.Fatalf("MAC = %v, want 40 lower-case hex characters", rd.MAC)
	}
	stored, err := s.RadioByRID(ctx, rid)
	if err != nil || stored.MAC == nil || *stored.MAC != *rd.MAC {
		t.Fatalf("stored radio = %+v, err %v", stored, err)
	}
}

func TestRegisterCompletesLegacyRadio(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	mac := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, err := s.CreateRadio(ctx, Radio{MAC: &mac}); err != nil {
		t.Fatalf("CreateRadio: %v", err)
	}

	rd, err := s.RegisterRadio(ctx, &mac, nil)
	if err != nil {
		t.Fatalf("RegisterRadio: %v", err)
	}
	if rd.RID == nil || !ridShape.MatchString(*rd.RID) {
		t.Fatalf("RID = %v, want a generated one", rd.RID)
	}
	stored, err := s.RadioByMAC(ctx, mac)
	if err != nil || stored.RID == nil || *stored.RID != *rd.RID {
		t.Fatalf("RID not persisted: %+v, err %v", stored, err)
	}
}

func TestRegisterCompletesMACForRIDRadio(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rid := "ABCDEFGHIJ0123456789"
	if _, err := s.CreateRadio(ctx, Radio{RID: &rid}); err != nil {
		t.Fatalf("CreateRadio: %v", err)
	}

	rd, err := s.RegisterRadio(ctx, nil, &rid)
	if err != nil {
		t.Fatalf("RegisterRadio: %v", err)
	}
	if rd.MAC == nil || !macShape.MatchString(*rd.MAC) {
		t.Fatalf("MAC = %v, want a generated one", rd.MAC)
	}
}

func TestRegisterRequiresExactlyOneIdentifier(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	mac := "cccccccccccccccccccccccccccccccc"
	rid := "ABCDEFGHIJ0123456789"

	if _, err := s.RegisterRadio(ctx, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("no identifier: err = %v, want ErrInvalid", err)
	}
	if _, err := s.RegisterRadio(ctx, &mac, &rid); !errors.Is(err, ErrInvalid) {
		t.Errorf("both identifiers: err = %v, want ErrInvalid", err)
	}
}
