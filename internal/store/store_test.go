package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

// A file name with characters of a URI opens that file, with the pragmas.
func TestOpenEscapesTheFileName(t *testing.T) {
	for _, name := range []string{"a#b.db", "a?b.db", "a%41b.db", "a b&c=d.db"} {
		path := filepath.Join(t.TempDir(), name)
		s, err := Open(path)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var fk int
		if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
			t.Errorf("%s: foreign_keys = %d, %v", name, fk, err)
		}
		s.Close()
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s: another file was opened: %v", name, err)
		}
	}
}

// The lists of a radio and the foreign keys are looked up with an index: SQLite does not read whole tables.
func TestIndexes(t *testing.T) {
	s, _ := openTemp(t)
	for _, q := range []string{
		"SELECT * FROM items WHERE radio_id = 1",
		"SELECT * FROM items WHERE category_id = 1",
		"SELECT * FROM last_streams WHERE item_id = 1",
		"SELECT * FROM last_streams WHERE browser_uuid = 'x'",
		"SELECT * FROM radio_merges WHERE target_radio_id = 1",
		"SELECT * FROM radios WHERE user_id = 1",
		"SELECT * FROM tokens WHERE user_id = 1",
	} {
		var id, parent, unused int
		var plan string
		if err := s.db.QueryRow("EXPLAIN QUERY PLAN "+q).Scan(&id, &parent, &unused, &plan); err != nil || !strings.HasPrefix(plan, "SEARCH") {
			t.Errorf("%s: plan %q, %v", q, plan, err)
		}
	}
}

// A new database is only readable for the user of the app. The permissions of an existing one stay.
func TestOpenCreatesAPrivateFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no file modes")
	}
	s, path := openTemp(t)
	mode := func() os.FileMode {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	if got := mode(); got != 0o600 {
		t.Errorf("new database has mode %o, want 600", got)
	}
	s.Close()
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if got := mode(); got != 0o640 {
		t.Errorf("existing database has mode %o, want 640", got)
	}
}

// A database of the first releases (schema 2) keeps all its data in the migrations to the current schema.
func TestMigrationsKeepTheData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "radio-api.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	old := &Store{db: db}
	if err := old.migrate(ctx, 2); err != nil {
		t.Fatal(err)
	}
	// the import is that of today, so it gets the column it needs, which schema 2 does not have
	if _, err := db.Exec("ALTER TABLE radios ADD COLUMN allowed_domain TEXT"); err != nil {
		t.Fatal(err)
	}
	if err := importDump(t, old, sampleDump()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("ALTER TABLE radios DROP COLUMN allowed_domain; UPDATE radios SET last_seen = 1000 + id"); err != nil {
		t.Fatal(err)
	}
	want := sampleDump()
	want.Radios[0].AllowedDomain = nil
	radios := func(s *Store) (all string) {
		if err := s.db.QueryRow(`SELECT group_concat(id || radio_token || last_seen, ' ') FROM (SELECT * FROM radios ORDER BY id)`).Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	before := radios(old)
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	assertDump(t, exportDump(t, s), want)
	if after := radios(s); after != before {
		t.Errorf("radios after the migrations: %s, want %s", after, before)
	}
	var broken int
	if err := s.db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil || broken != 0 {
		t.Errorf("%d broken references, %v", broken, err)
	}
	// the foreign keys are on again, and point to the new table
	last := sampleDump().Radios[len(sampleDump().Radios)-1].ID
	if _, err := s.db.Exec("INSERT INTO categories (radio_id, name) VALUES (?, 'of the last radio')", last); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRadio(ctx, last); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.db.QueryRow("SELECT count(*) FROM categories WHERE radio_id = ?", last).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d categories of the deleted radio, %v", left, err)
	}
	if rd := newRadio(t, s); rd.ID <= last {
		t.Errorf("new radio has ID %d, that of a deleted radio (%d) or lower", rd.ID, last)
	}
}

// The ID of a deleted radio is not used again, also after a restart and an import.
func TestRadioIDsAreNotReused(t *testing.T) {
	ctx := context.Background()
	s, path := openTemp(t)
	used := map[int]bool{}
	create := func(when string) {
		rd := newRadio(t, s)
		if used[rd.ID] {
			t.Errorf("%s: radio ID %d is used again", when, rd.ID)
		}
		used[rd.ID] = true
		if err := s.DeleteRadio(ctx, rd.ID); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		create("after a delete")
	}
	s.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	create("after a restart")
	empty := sampleDump()
	empty.Radios, empty.RadioMerges, empty.Categories, empty.Items, empty.FinishedEpisodes, empty.LastStreams = nil, nil, nil, nil, nil, nil
	if err := importDump(t, s, empty); err != nil {
		t.Fatal(err)
	}
	create("after an import")
}
