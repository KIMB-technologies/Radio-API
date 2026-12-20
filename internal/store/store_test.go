package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "radio-api.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func TestOpenAppliesMigrations(t *testing.T) {
	s, path := openTemp(t)

	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != currentSchema {
		t.Fatalf("user_version = %d, want %d", version, currentSchema)
	}

	for _, table := range []string{
		"users", "tokens", "radios", "radio_merges", "categories",
		"items", "finished_episodes", "last_streams", "radio_browser_known",
	} {
		var n int
		err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n)
		if err != nil || n != 1 {
			t.Errorf("table %s missing (count %d, err %v)", table, n, err)
		}
	}

	// reopening must not fail or change the version
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	if err := s2.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != currentSchema {
		t.Fatalf("after reopen user_version = %d (err %v), want %d", version, err, currentSchema)
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	s, path := openTemp(t)
	if _, err := s.db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2, err := Open(path)
	if err == nil {
		s2.Close()
		t.Fatal("Open accepted a newer schema version")
	}
	if !strings.Contains(err.Error(), "newer") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	s, _ := openTemp(t)
	_, err := s.db.Exec(`INSERT INTO items (radio_id, kind, name, url, type) VALUES (42, 'station', 'x', 'http://x', 'radio')`)
	if err == nil {
		t.Fatal("station for missing radio was accepted")
	}
}

func TestSchemaChecks(t *testing.T) {
	s, _ := openTemp(t)
	if _, err := s.db.Exec(`INSERT INTO radios (id, code, radio_token) VALUES (1, 'Zabcd', 'AAAAAAAAAAAAAAAAAAAAAAAAAA'), (10000, 'Zefgh', 'BBBBBBBBBBBBBBBBBBBBBBBBBB')`); err != nil {
		t.Fatalf("valid radios rejected (no id limit): %v", err)
	}
	if _, err := s.db.Exec(`INSERT INTO items (radio_id, kind, name, url, type) VALUES (1, 'station', 'x', 'http://x', 'radio')`); err != nil {
		t.Fatalf("valid item rejected: %v", err)
	}
	var id int
	if err := s.db.QueryRow(`SELECT id FROM items`).Scan(&id); err != nil || id != 1000 {
		t.Fatalf("first item id = %d (err %v), want 1000", id, err)
	}

	bad := []string{
		`INSERT INTO items (id, radio_id, kind, name, url, type) VALUES (999, 1, 'station', 'x', 'http://x', 'radio')`,
		`INSERT INTO items (radio_id, kind, name, url, type) VALUES (1, 'video', 'x', 'http://x', 'radio')`,
		`INSERT INTO items (radio_id, kind, name, url, type, proxy) VALUES (1, 'station', 'x', 'http://x', 'radio', 2)`,
		`INSERT INTO users (username, password_hash, is_admin) VALUES ('a', 'h', 2)`,
		`INSERT INTO categories (radio_id, name, favorite) VALUES (1, 'x', 2)`,
		`INSERT INTO radio_merges (radio_id, target_radio_id) VALUES (1, 1)`,
		`INSERT INTO last_streams (radio_id, played_at) VALUES (1, 0)`,
		`INSERT INTO radio_browser_known (uuid, name, url, fetched_at) VALUES ('short', 'x', 'http://x', 0)`,
	}
	for _, q := range bad {
		if _, err := s.db.Exec(q); err == nil {
			t.Errorf("statement was accepted: %s", q)
		}
	}
}

func TestConstraintErrorsAreMapped(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()

	if _, err := s.CreateUser(ctx, "dup", "hash", false); err != nil {
		t.Fatal(err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (username, password_hash) VALUES ('dup', 'x')`)
	if !isUnique(err) || isForeignKey(err) {
		t.Errorf("unique violation %v: isUnique %v, isForeignKey %v", err, isUnique(err), isForeignKey(err))
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO tokens (token_hash, user_id, created_at, expires_at) VALUES ('h', 99999, 0, 0)`)
	if !isForeignKey(err) || isUnique(err) {
		t.Errorf("foreign key violation %v: isForeignKey %v, isUnique %v", err, isForeignKey(err), isUnique(err))
	}
	if isUnique(errors.New("UNIQUE constraint failed")) {
		t.Error("isUnique matched a plain error by its text")
	}
}
