package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// The identifiers of the legacy test export; made up, like the rest of it.
const (
	legacyMAC1 = "1111111111111111111111111111111111111111"
	legacyMAC2 = "2222222222222222222222222222222222222222"
	legacyMAC3 = "3333333333333333333333333333333333333333"
	legacyRID1 = "LEGACYRID000000001"
	legacyRID3 = "LEGACYRID000000003"
)

// legacyExport is an export of the legacy app as its "Import & Export" page writes it (see ImExport.php):
// radio 1 has stations, podcasts, finished episodes (one in the old "<id>-url" form, one twice) and Radio-Browser
// stations; radio 2 is empty but has a finished episode; radio 3 has an invalid podcast; radio 7 is not in the
// table. Station B has no logo and no description, which the legacy app saves as "invalid" and "empty". PHP writes the empty objects as [].
const legacyExport = `{
	"__version__": "v3.0.2",
	"__date__": "22.12.2026 13:29:25",
	"env.json": {"some": "setting"},
	"podcasts_1.json": [
		{"name": "Pod A", "url": "https://pod.example.org/a.xml", "finalurl": true, "proxy": false, "type": "rss", "category": "World"},
		{"name": "Pod B", "url": "https://pod.example.org/b.xml", "finalurl": false, "proxy": true, "type": "nc", "category": ""}
	],
	"podcasts_2.json": [],
	"podcasts_3.json": [
		{"name": "Pod C", "url": "https://pod.example.org/c.xml", "finalurl": false, "proxy": false, "type": "rss", "category": "News"},
		{"name": "Bad", "url": "ftp://pod.example.org/c.xml", "finalurl": false, "proxy": false, "type": "rss", "category": ""}
	],
	"radiobrowser.json": {
		"1": {
			"3860273c-7ff0-4277-b612-2ea21a8cccbe": {"name": "Old one", "url": "http://rb.example.org/old", "time": 1700000000},
			"961b92e3-0601-11e8-ae97-52543be04c81": {"name": "New one", "url": "http://rb.example.org/new", "time": 1800000000}
		},
		"2": [],
		"3": []
	},
	"radios_1.json": [
		{"name": "Station A", "url": "http://stream.example.org/a", "logo": "http://img.example.org/a.png", "desc": "Text A", "proxy": false, "type": "radio", "category": "News"},
		{"name": "Station B", "url": "https://cloud.example.org/s/xyz", "logo": "invalid", "desc": "empty", "proxy": true, "type": "nc", "category": "World"}
	],
	"radios_2.json": [],
	"radios_3.json": [],
	"radios_7.json": [
		{"name": "Lost", "url": "http://stream.example.org/lost", "logo": "", "desc": "", "proxy": false, "type": "radio", "category": ""}
	],
	"table.json": {
		"macs": [],
		"ids": {
			"1": ["` + legacyMAC1 + `", "Zaaa1", "` + legacyRID1 + `"],
			"2": ["` + legacyMAC2 + `", "Zbbb2"],
			"3": ["` + legacyMAC3 + `", "Zccc3", "` + legacyRID3 + `"]
		},
		"codes": [],
		"rids": []
	},
	"unread.json": {
		"1": [
			"https://media.example.org/ep1.mp3",
			"3001-https://media.example.org/ep2.mp3",
			"https://media.example.org/ep1.mp3"
		],
		"2": ["https://media.example.org/ep9.mp3"],
		"3": []
	}
}`

func TestImportLegacy(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)

	// radio of a user with the MAC of legacy radio 1, and another with its R-ID: both are replaced
	user, err := s.CreateUser(ctx, "anna", "hash", false)
	if err != nil {
		t.Fatal(err)
	}
	byMAC, err := s.CreateRadio(ctx, Radio{UserID: &user.ID, MAC: ptr(legacyMAC1)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, byMAC.ID, ItemInput{Kind: KindStation, Name: "Old", URL: "http://old.example.org", Type: "radio"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRadio(ctx, Radio{RID: ptr(legacyRID1)}); err != nil {
		t.Fatal(err)
	}
	// legacy radio 2 is empty: the radio with its MAC stays
	keep, err := s.CreateRadio(ctx, Radio{MAC: ptr(legacyMAC2)})
	if err != nil {
		t.Fatal(err)
	}
	// a radio with the GUI code of legacy radio 3, but other identifiers: radio 3 gets a new code
	clash, err := s.CreateRadio(ctx, Radio{MAC: ptr("4444444444444444444444444444444444444444")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE radios SET code = 'Zccc3' WHERE id = ?`, clash.ID); err != nil {
		t.Fatal(err)
	}

	res, err := s.ImportLegacy(ctx, strings.NewReader(legacyExport))
	if err != nil {
		t.Fatalf("ImportLegacy: %v", err)
	}
	if len(res.Radios) != 2 || res.Radios[0].LegacyID != 1 || res.Radios[1].LegacyID != 3 {
		t.Fatalf("radios = %+v, want legacy 1 and 3", res.Radios)
	}
	if !slices.Equal(res.Skipped, []int{2}) {
		t.Errorf("skipped = %v, want [2]", res.Skipped)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "radios_7.json") {
		t.Errorf("warnings = %v, want one about radios_7.json", res.Warnings)
	}

	r1 := res.Radios[0]
	if r1.Code != "Zaaa1" || r1.CodeChanged || r1.Replaced != 2 {
		t.Errorf("radio 1 = %+v, want code Zaaa1 kept and 2 radios replaced", r1)
	}
	want := ImportResult{Categories: 3, Stations: 2, Podcasts: 2, FinishedEpisodes: 2, BrowserLatest: 2, Warnings: []string{}}
	if !equalResult(r1.Imported, want) {
		t.Errorf("radio 1 imported = %+v, want %+v", r1.Imported, want)
	}
	rd, err := s.GetRadio(ctx, r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rd.UserID != nil || rd.MAC == nil || *rd.MAC != legacyMAC1 || rd.RID == nil || *rd.RID != legacyRID1 {
		t.Errorf("radio 1 = %+v, want no user, legacy MAC and R-ID", rd)
	}
	if _, err := s.GetRadio(ctx, byMAC.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("replaced radio: err = %v, want ErrNotFound", err)
	}
	if _, err := s.GetRadio(ctx, keep.ID); err != nil {
		t.Errorf("radio of the empty legacy radio: %v, want it kept", err)
	}

	d, err := s.ExportRadio(ctx, r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	cats := map[int]string{}
	for _, c := range d.Categories {
		cats[c.ID] = c.Name
	}
	var got []string
	for _, st := range d.Stations {
		got = append(got, st.Name+"/"+catName(cats, st.CategoryID))
	}
	for _, p := range d.Podcasts {
		got = append(got, p.Name+"/"+catName(cats, p.CategoryID))
	}
	// the Radio-Browser stations newest first
	wantItems := []string{"Station A/News", "Station B/World", "New one/" + BrowserLatestCategory,
		"Old one/" + BrowserLatestCategory, "Pod A/World", "Pod B/"}
	if !slices.Equal(got, wantItems) {
		t.Errorf("items = %v, want %v", got, wantItems)
	}
	if p := d.Podcasts[0]; !p.FinalURL || p.Type != "rss" || d.Podcasts[1].Type != "nc" || !d.Podcasts[1].Proxy {
		t.Errorf("podcasts = %+v, want the flags and types of the export", d.Podcasts)
	}
	if st := d.Stations[0]; st.Description != "Text A" || st.Logo != "http://img.example.org/a.png" {
		t.Errorf("station A = %+v", st)
	}
	// "invalid" and "empty" are how the legacy app saves an empty logo and description
	if st := d.Stations[1]; st.Logo != "" || st.Description != "" {
		t.Errorf("station B = %+v, want no logo and no description", st)
	}
	if !slices.Equal(d.FinishedEpisodes, []string{"https://media.example.org/ep1.mp3", "https://media.example.org/ep2.mp3"}) {
		t.Errorf("finished = %v", d.FinishedEpisodes)
	}
	if len(d.LastStreams) != 0 {
		t.Errorf("last streams = %+v, want none", d.LastStreams)
	}

	r3 := res.Radios[1]
	if !r3.CodeChanged || r3.Code == "Zccc3" || !codePattern.MatchString(r3.Code) {
		t.Errorf("radio 3 = %+v, want a new code", r3)
	}
	if r3.Imported.Podcasts != 1 || len(r3.Imported.Warnings) != 1 || !strings.Contains(r3.Imported.Warnings[0], `"Bad"`) {
		t.Errorf("radio 3 imported = %+v, want 1 podcast and a warning about Bad", r3.Imported)
	}
}

func TestImportLegacyInvalidIdentifiers(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)

	doc := `{"table.json": {"ids": {
			"1": ["not-a-mac", "bad", "lowercase-rid"],
			"2": ["not-a-mac", "Zbbb2", "LEGACYRID000000002"]
		}},
		"radios_1.json": [{"name": "A", "url": "http://a.example.org", "type": "radio"}],
		"radios_2.json": [{"name": "B", "url": "http://b.example.org", "type": "radio"}]}`
	res, err := s.ImportLegacy(ctx, strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Skipped, []int{1}) || len(res.Radios) != 1 {
		t.Fatalf("result = %+v, want radio 1 skipped (no MAC or R-ID) and radio 2 imported", res)
	}
	rd, err := s.GetRadio(ctx, res.Radios[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if rd.MAC != nil || rd.RID == nil || len(res.Radios[0].Imported.Warnings) != 1 {
		t.Errorf("radio 2 = %+v, warnings %v; want no MAC, the R-ID and a warning", rd, res.Radios[0].Imported.Warnings)
	}
}

func TestImportLegacyRejects(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	if _, err := s.CreateRadio(ctx, Radio{MAC: ptr(legacyMAC1)}); err != nil {
		t.Fatal(err)
	}
	for name, doc := range map[string]string{
		"not JSON":      `{`,
		"no table":      `{"radios_1.json": []}`,
		"unknown entry": `{"table.json": {"ids": {}}, "users.json": []}`,
		"bad ID":        `{"table.json": {"ids": {"0": ["` + legacyMAC1 + `", "Zaaa1"]}}}`,
		"MAC twice": `{"table.json": {"ids": {"1": ["` + legacyMAC2 + `", "Zaaa1"], "2": ["` + legacyMAC2 + `", "Zaaa2"]}},
			"radios_1.json": [{"name": "A", "url": "http://a.example.org", "type": "radio"}]}`,
		"unknown field": `{"table.json": {"ids": {"1": ["` + legacyMAC1 + `", "Zaaa1"]}},
			"radios_1.json": [{"name": "A", "url": "http://a.example.org", "type": "radio", "color": "red"}]}`,
		"two objects": `{"table.json": {"ids": {}}} {}`,
	} {
		if _, err := s.ImportLegacy(ctx, strings.NewReader(doc)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	// nothing changed
	list, err := s.ListRadios(ctx, nil)
	if err != nil || len(list) != 1 || *list[0].MAC != legacyMAC1 {
		t.Errorf("radios = %+v (err %v), want the one radio unchanged", list, err)
	}
}

func catName(cats map[int]string, id *int) string {
	if id == nil {
		return ""
	}
	return cats[*id]
}

func equalResult(a, b ImportResult) bool {
	return a.Categories == b.Categories && a.Stations == b.Stations && a.Podcasts == b.Podcasts &&
		a.FinishedEpisodes == b.FinishedEpisodes && a.LastStreams == b.LastStreams &&
		a.BrowserLatest == b.BrowserLatest && slices.Equal(a.Warnings, b.Warnings)
}
