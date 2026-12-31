package store

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	buildinfo "kimb-technologies.eu/radio-api"
)

func ptr[T any](v T) *T {
	return &v
}

const testUUID = "0123456789abcdef0123456789abcdef"

// newDump returns a document with all lists initialized (empty, not nil) so it compares equal to an export.
func newDump() Dump {
	return Dump{
		Format:            formatName,
		AppVersion:        buildinfo.Current().Version,
		FormatVersion:     formatVersion,
		SchemaVersion:     currentSchema,
		Users:             []User{},
		Radios:            []Radio{},
		RadioMerges:       []RadioMerge{},
		Categories:        []Category{},
		Items:             []Item{},
		RadioBrowserKnown: []BrowserStation{},
		FinishedEpisodes:  []FinishedEpisode{},
		LastStreams:       []LastStream{},
	}
}

func sampleDump() Dump {
	d := newDump()
	d.Users = []User{
		{ID: 1, Username: "admin", PasswordHash: "pbkdf2-sha256$600000$salt$hash", IsAdmin: true},
		{ID: 2, Username: "anna", PasswordHash: "pbkdf2-sha256$600000$salt2$hash2", IsAdmin: false},
	}
	d.Radios = []Radio{
		{ID: 1, UserID: ptr(2), MAC: ptr("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"), RID: ptr("NAJJG59PI2T0K1L7L5Y8"), Code: "ZdsY0",
			AllowedDomain: ptr("home.example, 192.0.2.0/24")},
		{ID: 2, MAC: nil, RID: ptr("ABCDEFGHIJ"), Code: "Zabc1"},
		{ID: 10000, Code: "Zbig1"}, // no upper limit for radio ids
	}
	d.RadioMerges = []RadioMerge{{RadioID: 2, TargetRadioID: 1}}
	d.Categories = []Category{{ID: 1, RadioID: 1, Name: "News", Favorite: true}}
	d.Items = []Item{
		{ID: 1000, RadioID: 1, Kind: "station", Name: "NDR Info", Description: "News",
			Logo: "https://example.org/logo.png", URL: "https://example.org/stream", Type: "radio",
			Proxy: true, CategoryID: ptr(1)},
		{ID: 1001, RadioID: 1, Kind: "podcast", Name: "Tech Pod",
			URL: "https://example.org/feed.xml", Type: "rss", FinalURL: true},
	}
	d.RadioBrowserKnown = []BrowserStation{
		{UUID: testUUID, Name: "Some Station", URL: "https://example.org/s", FetchedAt: 1700000000},
	}
	d.FinishedEpisodes = []FinishedEpisode{{RadioID: 1, URL: "https://example.org/ep1.mp3"}}
	d.LastStreams = []LastStream{
		{RadioID: 1, BrowserUUID: ptr(testUUID), PlayedAt: 1700000000},
		{RadioID: 1, ItemID: ptr(1000), PlayedAt: 1700000100},
	}
	return d
}

func encodeDump(t *testing.T, d Dump) []byte {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func exportDump(t *testing.T, s *Store) Dump {
	t.Helper()
	var buf bytes.Buffer
	if err := s.Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	var d Dump
	if err := json.Unmarshal(buf.Bytes(), &d); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if d.ExportedAt.IsZero() {
		t.Error("export has no exported_at")
	}
	d.ExportedAt = d.ExportedAt.UTC().Truncate(0)
	return d
}

func importDump(t *testing.T, s *Store, d Dump) error {
	t.Helper()
	return s.Import(context.Background(), bytes.NewReader(encodeDump(t, d)))
}

func assertDump(t *testing.T, got, want Dump) {
	t.Helper()
	want.ExportedAt = got.ExportedAt
	if !reflect.DeepEqual(got, want) {
		gb, _ := json.MarshalIndent(got, "", "  ")
		wb, _ := json.MarshalIndent(want, "", "  ")
		t.Fatalf("dump differs\n got: %s\nwant: %s", gb, wb)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	s1, _ := openTemp(t)
	if err := importDump(t, s1, sampleDump()); err != nil {
		t.Fatalf("Import sample: %v", err)
	}
	assertDump(t, exportDump(t, s1), sampleDump())

	// export as raw bytes, import into a fresh database, export again
	var buf bytes.Buffer
	if err := s1.Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	s2, _ := openTemp(t)
	if err := s2.Import(context.Background(), &buf); err != nil {
		t.Fatalf("Import of export: %v", err)
	}
	assertDump(t, exportDump(t, s2), sampleDump())
}

func TestImportReplacesExistingData(t *testing.T) {
	s, _ := openTemp(t)
	if err := importDump(t, s, sampleDump()); err != nil {
		t.Fatal(err)
	}

	small := newDump()
	small.Radios = []Radio{{ID: 7, Code: "Zxyz1"}}
	if err := importDump(t, s, small); err != nil {
		t.Fatalf("Import small: %v", err)
	}
	assertDump(t, exportDump(t, s), small)
}

// A dump of an older schema with the same data can be imported, so a backup outlives an update that adds indexes or a value
// that may be missing.
func TestImportOlderSchema(t *testing.T) {
	s, _ := openTemp(t)
	d := sampleDump()
	d.SchemaVersion = minDumpSchema
	d.Radios[0].AllowedDomain = nil
	// files of older versions do not have the key
	doc := bytes.ReplaceAll(encodeDump(t, d), []byte(`,"allowed_domain":null`), nil)
	if bytes.Contains(doc, []byte("allowed_domain")) {
		t.Fatal("the document still has allowed_domain")
	}
	if err := s.Import(context.Background(), bytes.NewReader(doc)); err != nil {
		t.Fatal(err)
	}
	want := d
	want.SchemaVersion = currentSchema
	assertDump(t, exportDump(t, s), want)
}

func TestImportRejectsInvalidDumpAndKeepsData(t *testing.T) {
	cases := map[string]func(d *Dump){
		"wrong format":         func(d *Dump) { d.Format = "other" },
		"newer format version": func(d *Dump) { d.FormatVersion = 2 },
		"newer schema version": func(d *Dump) { d.SchemaVersion = currentSchema + 1 },
		"old schema version":   func(d *Dump) { d.SchemaVersion = minDumpSchema - 1 },
		"invalid radio code":   func(d *Dump) { d.Radios[0].Code = "bad" },
		"invalid MAC":          func(d *Dump) { d.Radios[0].MAC = ptr("XYZ") },
		"invalid RID":          func(d *Dump) { d.Radios[0].RID = ptr("short") },
		"invalid networks":     func(d *Dump) { d.Radios[0].AllowedDomain = ptr("192.0.2.300") },
		"user without hash":    func(d *Dump) { d.Users[0].PasswordHash = "" },
		"item id below 1000":   func(d *Dump) { d.Items[0].ID = 999 },
		"invalid item kind":    func(d *Dump) { d.Items[1].Kind = "video" },
		"invalid item url":     func(d *Dump) { d.Items[0].URL = "javascript:alert(1)" },
		"invalid item logo":    func(d *Dump) { d.Items[0].Logo = "ftp://example.org/logo.png" },
		"item of missing radio": func(d *Dump) {
			d.Items = append(d.Items, Item{ID: 1002, RadioID: 99, Kind: "station", Name: "x", URL: "http://x", Type: "radio"})
		},
		"radio of missing user":          func(d *Dump) { d.Radios[0].UserID = ptr(99) },
		"merge into missing radio":       func(d *Dump) { d.RadioMerges[0].TargetRadioID = 99 },
		"self merge":                     func(d *Dump) { d.RadioMerges[0].TargetRadioID = d.RadioMerges[0].RadioID },
		"last stream of unknown station": func(d *Dump) { d.LastStreams[0].BrowserUUID = ptr(strings.Repeat("f", 32)) },
		"last stream with two targets":   func(d *Dump) { d.LastStreams[1].BrowserUUID = ptr(testUUID) },
		"last stream without target":     func(d *Dump) { d.LastStreams[1].ItemID = nil },
	}

	s, _ := openTemp(t)
	if err := importDump(t, s, sampleDump()); err != nil {
		t.Fatal(err)
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d := sampleDump()
			mutate(&d)
			if err := importDump(t, s, d); err == nil {
				t.Fatal("invalid dump was accepted")
			}
			assertDump(t, exportDump(t, s), sampleDump())
		})
	}
}

func TestTokensAreNotExported(t *testing.T) {
	s, _ := openTemp(t)
	if err := importDump(t, s, sampleDump()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO tokens (token_hash, user_id, created_at, expires_at) VALUES ('h', 2, 0, 9999999999)`); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := s.Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"tokens"} {
		if _, ok := raw[key]; ok {
			t.Errorf("export contains %q", key)
		}
	}

	// import replaces the users, so their tokens are removed as well
	if err := importDump(t, s, sampleDump()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM tokens`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("tokens after import = %d (err %v), want 0", n, err)
	}
}

func TestDeletingUserDeletesRadioData(t *testing.T) {
	s, _ := openTemp(t)
	if err := importDump(t, s, sampleDump()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM users WHERE id = 2`); err != nil {
		t.Fatal(err)
	}

	// radio 1 belongs to user 2; its private data must be gone
	checks := map[string]string{
		"radio":             `SELECT count(*) FROM radios WHERE id = 1`,
		"items":             `SELECT count(*) FROM items WHERE radio_id = 1`,
		"categories":        `SELECT count(*) FROM categories WHERE radio_id = 1`,
		"finished episodes": `SELECT count(*) FROM finished_episodes WHERE radio_id = 1`,
		"last streams":      `SELECT count(*) FROM last_streams WHERE radio_id = 1`,
	}
	for name, q := range checks {
		var n int
		if err := s.db.QueryRow(q).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s left after deleting the owner: %d (err %v)", name, n, err)
		}
	}

	// the shared Radio-Browser cache is not owned by a radio
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM radio_browser_known`).Scan(&n); err != nil || n != 1 {
		t.Errorf("radio_browser_known rows = %d (err %v), want 1", n, err)
	}
}

func TestDeletingBrowserStationRemovesLastStreams(t *testing.T) {
	s, _ := openTemp(t)
	if err := importDump(t, s, sampleDump()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM radio_browser_known WHERE uuid = ?`, testUUID); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM last_streams WHERE browser_uuid = ?`, testUUID).Scan(&n); err != nil || n != 0 {
		t.Errorf("last streams of deleted station = %d (err %v), want 0", n, err)
	}
	// the local item history is kept
	if err := s.db.QueryRow(`SELECT count(*) FROM last_streams WHERE item_id = 1000`).Scan(&n); err != nil || n != 1 {
		t.Errorf("item last streams = %d (err %v), want 1", n, err)
	}
}

func TestDeletingMergeTargetUnmergesRadio(t *testing.T) {
	s, _ := openTemp(t)
	if err := importDump(t, s, sampleDump()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM radios WHERE id = 1`); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM radio_merges WHERE radio_id = 2`).Scan(&n); err != nil || n != 0 {
		t.Errorf("merge rows of radio 2 = %d (err %v), want 0", n, err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM radios WHERE id = 2`).Scan(&n); err != nil || n != 1 {
		t.Errorf("radio 2 rows = %d (err %v), want 1", n, err)
	}
}

func TestImportRejectsUnknownFields(t *testing.T) {
	s, _ := openTemp(t)
	doc := []byte(`{"format":"radio-api-export","format_version":1,"schema_version":1,"unexpected":true}`)
	if err := s.Import(context.Background(), bytes.NewReader(doc)); err == nil {
		t.Fatal("document with unknown field was accepted")
	}
}

// The version of the app in a file is only for the user: an import takes a file of any version, or without one.
func TestImportIgnoresAppVersion(t *testing.T) {
	s, _ := openTemp(t)
	d := sampleDump()
	d.AppVersion = "v99.0.0"
	if err := importDump(t, s, d); err != nil {
		t.Fatalf("other version: %v", err)
	}
	assertDump(t, exportDump(t, s), sampleDump()) // an export has the version of this app

	doc := bytes.Replace(encodeDump(t, d), []byte(`"app_version":"v99.0.0",`), nil, 1)
	if bytes.Contains(doc, []byte("app_version")) {
		t.Fatal("app_version is still in the document")
	}
	if err := s.Import(context.Background(), bytes.NewReader(doc)); err != nil {
		t.Fatalf("without version: %v", err)
	}
}
