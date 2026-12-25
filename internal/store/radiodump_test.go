package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// radioWithContent returns a radio with a favorite category, a station in it, a podcast, a finished episode and
// two last streams: the podcast and a Radio-Browser station.
func radioWithContent(t *testing.T, s *Store) Radio {
	t.Helper()
	ctx := context.Background()
	rd, err := s.CreateRadio(ctx, Radio{MAC: ptr("aaaaaaaaaaaaaaaaaaaaaaaaaaaa")})
	if err != nil {
		t.Fatal(err)
	}
	cat, err := s.CreateCategory(ctx, rd.ID, "News", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, rd.ID, ItemInput{Kind: KindStation, Name: "Station", Description: "Text",
		Logo: "https://img.example.org/s.png", URL: "https://stream.example.org/s", Type: "radio", Proxy: true, CategoryID: &cat.ID}); err != nil {
		t.Fatal(err)
	}
	pod, err := s.CreateItem(ctx, rd.ID, ItemInput{Kind: KindPodcast, Name: "Pod", URL: "https://pod.example.org/feed.xml",
		Type: "rss", FinalURL: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetFinished(ctx, rd.ID, "https://media.example.org/ep1.mp3", true); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLastItemStream(ctx, rd.ID, pod.ID, 1700000100); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertBrowserStations(ctx, []BrowserStation{{UUID: testUUID, Name: "RB Station",
		URL: "https://rb.example.org/s", Logo: "https://rb.example.org/l.png", FetchedAt: 1700000000}}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLastStream(ctx, rd.ID, testUUID, 1700000200); err != nil {
		t.Fatal(err)
	}
	return rd
}

// exportJSON returns the export of radioID as JSON.
func exportJSON(t *testing.T, s *Store, radioID int) []byte {
	t.Helper()
	d, err := s.ExportRadio(context.Background(), radioID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestExportRadio(t *testing.T) {
	s, _ := openTemp(t)
	rd := radioWithContent(t, s)

	d, err := s.ExportRadio(context.Background(), rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Format != radioFormatName || d.FormatVersion != radioFormatVersion {
		t.Errorf("header = %q %d", d.Format, d.FormatVersion)
	}
	if len(d.Categories) != 1 || !d.Categories[0].Favorite || len(d.Stations) != 1 || len(d.Podcasts) != 1 {
		t.Fatalf("export = %+v", d)
	}
	if st := d.Stations[0]; st.CategoryID == nil || *st.CategoryID != d.Categories[0].ID || !st.Proxy || st.Description != "Text" {
		t.Errorf("station = %+v", st)
	}
	if !slices.Equal(d.FinishedEpisodes, []string{"https://media.example.org/ep1.mp3"}) {
		t.Errorf("finished = %v", d.FinishedEpisodes)
	}
	// newest first: the Radio-Browser station with its data, then the podcast
	if len(d.LastStreams) != 2 || d.LastStreams[0].RadioBrowser == nil || d.LastStreams[0].RadioBrowser.Name != "RB Station" ||
		d.LastStreams[1].ItemID == nil || *d.LastStreams[1].ItemID != d.Podcasts[0].ID {
		t.Errorf("last streams = %+v", d.LastStreams)
	}
	// the radio itself is not part of it
	if b := exportJSON(t, s, rd.ID); bytes.Contains(b, []byte(*rd.MAC)) || bytes.Contains(b, []byte(rd.Code)) ||
		bytes.Contains(b, []byte(rd.RadioToken)) {
		t.Errorf("export contains an identifier of the radio: %s", b)
	}
	if _, err := s.ExportRadio(context.Background(), 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown radio: err = %v, want ErrNotFound", err)
	}
}

func TestImportRadio(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	src := radioWithContent(t, s)
	export := exportJSON(t, s, src.ID)

	dst, err := s.CreateRadio(ctx, Radio{RID: ptr("ABCDEFGHIJ")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, dst.ID, ItemInput{Kind: KindStation, Name: "Mine", URL: "https://mine.example.org", Type: "radio"}); err != nil {
		t.Fatal(err)
	}

	// append: the station of dst stays
	res, err := s.ImportRadio(ctx, dst.ID, bytes.NewReader(export), false)
	if err != nil {
		t.Fatal(err)
	}
	want := ImportResult{Categories: 2, Stations: 1, Podcasts: 1, FinishedEpisodes: 1, LastStreams: 1, BrowserLatest: 1, Warnings: []string{}}
	if !equalResult(res, want) {
		t.Errorf("append = %+v, want %+v", res, want)
	}
	names := func() []string {
		items, err := s.ListItems(ctx, dst.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range items {
			out = append(out, it.Name)
		}
		return out
	}
	if got := names(); !slices.Equal(got, []string{"Mine", "Station", "Pod", "RB Station"}) {
		t.Errorf("items after append = %v", got)
	}
	recent, err := s.ListLastStreams(ctx, dst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 || recent[0].Item == nil || recent[0].Item.Name != "Pod" || recent[0].PlayedAt != 1700000100 {
		t.Errorf("last streams = %+v, want the podcast only", recent)
	}
	cats, err := s.ListCategories(ctx, dst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cats) != 2 || cats[0].Name != "News" || !cats[0].Favorite || cats[1].Name != BrowserLatestCategory {
		t.Errorf("categories = %+v", cats)
	}

	// append again: nothing new
	res, err = s.ImportRadio(ctx, dst.ID, bytes.NewReader(export), false)
	if err != nil {
		t.Fatal(err)
	}
	if want := (ImportResult{LastStreams: 1, Warnings: []string{}}); !equalResult(res, want) {
		t.Errorf("second append = %+v, want %+v", res, want)
	}
	if got := names(); len(got) != 4 {
		t.Errorf("items after second append = %v, want no duplicates", got)
	}

	// replace: the station of dst is gone
	if _, err := s.ImportRadio(ctx, dst.ID, bytes.NewReader(export), true); err != nil {
		t.Fatal(err)
	}
	if got := names(); !slices.Equal(got, []string{"Station", "Pod", "RB Station"}) {
		t.Errorf("items after replace = %v", got)
	}
	after, err := s.GetRadio(ctx, dst.ID)
	if err != nil || after.Code != dst.Code || after.RadioToken != dst.RadioToken {
		t.Errorf("radio after replace = %+v (err %v), want it unchanged", after, err)
	}
}

func TestImportRadioSkipsInvalid(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rd, err := s.CreateRadio(ctx, Radio{RID: ptr("ABCDEFGHIJ")})
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"format": "radio-api-radio-export", "format_version": 1, "exported_at": "2026-12-22T12:00:00Z",
		"categories": [{"id": 1, "name": " ", "favorite": false}],
		"stations": [
			{"id": 5, "name": "Good", "description": "", "logo": "", "url": "https://ok.example.org", "type": "radio", "proxy": false, "category_id": 7},
			{"id": 6, "name": "Bad", "description": "", "logo": "", "url": "javascript:alert(1)", "type": "radio", "proxy": false, "category_id": null}
		],
		"podcasts": [],
		"finished_episodes": ["not a url"],
		"last_streams": [{"played_at": 1, "item_id": 6}, {"played_at": 2}]}`
	res, err := s.ImportRadio(ctx, rd.ID, strings.NewReader(doc), false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Stations != 1 || res.Categories != 0 || res.FinishedEpisodes != 0 || res.LastStreams != 0 || len(res.Warnings) != 6 {
		t.Errorf("result = %+v, want 1 station and 6 warnings", res)
	}
}

func TestImportRadioRejects(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	src := radioWithContent(t, s)
	export := exportJSON(t, s, src.ID)

	for name, doc := range map[string]string{
		"not JSON":      `{`,
		"other format":  strings.Replace(string(export), radioFormatName, "radio-api-export", 1),
		"other version": strings.Replace(string(export), `"format_version":1`, `"format_version":2`, 1),
		"unknown field": strings.Replace(string(export), `"stations"`, `"color":1,"stations"`, 1),
	} {
		if _, err := s.ImportRadio(ctx, src.ID, strings.NewReader(doc), true); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := s.ImportRadio(ctx, 9999, bytes.NewReader(export), false); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown radio: err = %v, want ErrNotFound", err)
	}

	// a merged radio uses the content of its target and cannot import
	merged, err := s.CreateRadio(ctx, Radio{RID: ptr("ABCDEFGHIJ")})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMergeTarget(ctx, merged.ID, src.Code, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportRadio(ctx, merged.ID, bytes.NewReader(export), true); !errors.Is(err, ErrConflict) {
		t.Errorf("merged radio: err = %v, want ErrConflict", err)
	}

	// nothing changed by the failed imports
	if got := exportJSON(t, s, src.ID); !bytes.Equal(withoutDate(got), withoutDate(export)) {
		t.Errorf("content changed:\n%s\nwant\n%s", got, export)
	}
}

// withoutDate removes the export time, the only part of an export that changes by itself.
func withoutDate(b []byte) []byte {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		panic(err)
	}
	delete(m, "exported_at")
	out, _ := json.Marshal(m)
	return out
}

// A document with far more entries than a radio can have is read up to a limit, and the rest is one warning per list.
func TestImportRadioReadsLimitedLists(t *testing.T) {
	old := maxFinished
	maxFinished = 10
	defer func() { maxFinished = old }()
	ctx := context.Background()
	s, _ := openTemp(t)
	rd := newRadio(t, s)

	var finished, cats []string
	for i := range 25 {
		finished = append(finished, fmt.Sprintf(`"http://e.org/%d"`, i))
	}
	for i := range 2*MaxCategories + 7 {
		cats = append(cats, fmt.Sprintf(`{"id":%d,"name":"c%d"}`, i, i))
	}
	doc := `{"stations":[{}` + strings.Repeat(",{}", 2*MaxItems+99) + `],"podcasts":null,"categories":[` + strings.Join(cats, ",") +
		`],"finished_episodes":[` + strings.Join(finished, ",") + `],"format":"radio-api-radio-export","format_version":1}`
	res, err := s.ImportRadio(ctx, rd.ID, strings.NewReader(doc), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"stations: too many entries, the last 100 are left out",
		"categories: too many entries, the last 7 are left out",
		"finished_episodes: too many entries, the last 5 are left out",
	} {
		if !slices.Contains(res.Warnings, want) {
			t.Errorf("no warning %q", want)
		}
	}
	// one for each station and category that was read and not added, and the three above
	if n := 2*MaxItems + MaxCategories + 3; len(res.Warnings) != n || res.Categories != MaxCategories {
		t.Errorf("%d warnings, %d categories, want %d and %d", len(res.Warnings), res.Categories, n, MaxCategories)
	}
	if set, err := s.FinishedURLs(ctx, rd.ID); err != nil || len(set) != maxFinished || !set["http://e.org/19"] || res.FinishedEpisodes != maxFinished {
		t.Errorf("finished = %v, %v, reported %d", set, err, res.FinishedEpisodes)
	}
}
