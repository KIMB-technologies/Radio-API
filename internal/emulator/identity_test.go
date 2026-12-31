package emulator

import (
	"os"
	"path/filepath"
	"testing"

	"kimb-technologies.eu/radio-api/internal/radioid"
)

func TestNewIdentityIsValid(t *testing.T) {
	for i := 0; i < 20; i++ {
		id, err := NewIdentity()
		if err != nil {
			t.Fatal(err)
		}
		if !radioid.ValidMAC(id.MAC) || !radioid.ValidRID(id.RID) {
			t.Fatalf("invalid identity %+v", id)
		}
	}
}

func TestLoadIdentityCreatesAndKeeps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "radio-emulator", "identity.json")
	first, created, err := LoadIdentity(path)
	if err != nil || !created {
		t.Fatalf("first load: created %v, err %v", created, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Errorf("identity file is readable by others: %v", info.Mode().Perm())
	}
	second, created, err := LoadIdentity(path)
	if err != nil || created {
		t.Fatalf("second load: created %v, err %v", created, err)
	}
	if first != second {
		t.Errorf("identity changed between runs: %+v and %+v", first, second)
	}
}

func TestLoadIdentityRejectsBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	if err := os.WriteFile(path, []byte(`{"mac":"not-a-mac","rid":"X"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadIdentity(path); err == nil {
		t.Fatal("want an error for an invalid identity file")
	}
}

func TestOverride(t *testing.T) {
	id := Identity{MAC: "c0d414e16b8a0789796e088387337fab", RID: "NAJJG59PI2T0K1L7L5Y8"}
	got, err := id.Override("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "")
	if err != nil || got.MAC != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || got.RID != id.RID {
		t.Fatalf("override mac: %+v, %v", got, err)
	}
	if _, err := id.Override("ABC", ""); err == nil {
		t.Error("want an error for a bad MAC")
	}
	if _, err := id.Override("", "lower-case-rid"); err == nil {
		t.Error("want an error for a bad R-ID")
	}
}
