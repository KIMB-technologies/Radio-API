package store

import (
	"context"
	"fmt"
	"testing"
)

// browserID returns a valid 32 digit station ID for n.
func browserID(n int) string {
	return fmt.Sprintf("%032x", n)
}

func TestBrowserStationsAndLastStreams(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rd := newRadio(t, s)

	if err := s.UpsertBrowserStations(ctx, []BrowserStation{
		{UUID: browserID(1), Name: "One", URL: "https://example.com/1", FetchedAt: 10},
		{UUID: browserID(2), Name: "Two", URL: "https://example.com/2", FetchedAt: 10},
	}); err != nil {
		t.Fatal(err)
	}
	// A known station gets its data replaced.
	if err := s.UpsertBrowserStations(ctx, []BrowserStation{
		{UUID: browserID(1), Name: "One new", URL: "https://example.com/1b", Logo: "logo", Description: "desc", FetchedAt: 20},
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.AddLastStream(ctx, rd.ID, browserID(1), 100); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLastStream(ctx, rd.ID, browserID(2), 200); err != nil {
		t.Fatal(err)
	}
	// Playing station 1 again moves it to the front.
	if err := s.AddLastStream(ctx, rd.ID, browserID(1), 300); err != nil {
		t.Fatal(err)
	}

	list, err := s.ListLastStreams(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Browser == nil || list[0].Browser.UUID != browserID(1) || list[0].Browser.Name != "One new" ||
		list[0].Browser.Description != "desc" || list[0].Browser.FetchedAt != 20 || list[1].Browser.UUID != browserID(2) {
		t.Fatalf("last streams = %+v", list)
	}

	if err := s.AddLastStream(ctx, 99999, browserID(1), 1); err != ErrNotFound {
		t.Errorf("unknown radio: err = %v, want ErrNotFound", err)
	}
	if _, err := s.ListLastStreams(ctx, 99999); err != ErrNotFound {
		t.Errorf("list of unknown radio: err = %v, want ErrNotFound", err)
	}
}

func TestLastStreamsKeepNewest(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rd := newRadio(t, s)

	const total = browserLastMax + 5
	stations := make([]BrowserStation, 0, total)
	for i := 1; i <= total; i++ {
		stations = append(stations, BrowserStation{UUID: browserID(i), Name: "S", URL: "https://example.com", FetchedAt: 1})
	}
	if err := s.UpsertBrowserStations(ctx, stations); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= total; i++ {
		if err := s.AddLastStream(ctx, rd.ID, browserID(i), int64(i)); err != nil {
			t.Fatal(err)
		}
	}

	list, err := s.ListLastStreams(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != browserLastMax {
		t.Fatalf("kept %d last streams, want %d", len(list), browserLastMax)
	}
	if list[0].Browser.UUID != browserID(total) || list[len(list)-1].Browser.UUID != browserID(total-browserLastMax+1) {
		t.Errorf("kept the wrong streams: first %s, last %s", list[0].Browser.UUID, list[len(list)-1].Browser.UUID)
	}
}

func TestBrowserKnownIsLimited(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rd := newRadio(t, s)

	old := browserKnownMax
	browserKnownMax = 3
	t.Cleanup(func() { browserKnownMax = old })

	station := func(n int, fetched int64) BrowserStation {
		return BrowserStation{UUID: browserID(n), Name: fmt.Sprint(n), URL: "https://example.com/", FetchedAt: fetched}
	}
	// station 1 is the oldest, but in the last streams, so it is kept
	if err := s.UpsertBrowserStations(ctx, []BrowserStation{station(1, 1), station(2, 2), station(3, 3)}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLastStream(ctx, rd.ID, browserID(1), 1); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertBrowserStations(ctx, []BrowserStation{station(4, 4), station(5, 5)}); err != nil {
		t.Fatal(err)
	}

	var uuids []string
	rows, err := s.db.QueryContext(ctx, `SELECT uuid FROM radio_browser_known ORDER BY uuid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			t.Fatal(err)
		}
		uuids = append(uuids, u)
	}
	want := []string{browserID(1), browserID(4), browserID(5)}
	if fmt.Sprint(uuids) != fmt.Sprint(want) {
		t.Fatalf("kept stations = %v, want %v", uuids, want)
	}
}

// The last streams of a radio are one quota over Radio-Browser stations and its own items: adding any
// last stream trims the least recently played ones of both kinds.
func TestLastStreamsQuotaSharedAcrossTypes(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rd := newRadio(t, s)

	const browserCount = 30
	const itemCount = 20
	stations := make([]BrowserStation, 0, browserCount)
	for i := 1; i <= browserCount; i++ {
		stations = append(stations, BrowserStation{UUID: browserID(i), Name: "S", URL: "https://example.com", FetchedAt: 1})
	}
	if err := s.UpsertBrowserStations(ctx, stations); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= browserCount; i++ {
		if err := s.AddLastStream(ctx, rd.ID, browserID(i), int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	// own stations, played after the Radio-Browser ones: they are the newest entries
	for i := 1; i <= itemCount; i++ {
		item, err := s.CreateItem(ctx, rd.ID, ItemInput{Kind: "station", Name: "Own", URL: "https://example.com/own", Type: "radio"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddLastItemStream(ctx, rd.ID, item.ID, int64(100+i)); err != nil {
			t.Fatal(err)
		}
	}

	list, err := s.ListLastStreams(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	// the quota is 40: the 20 own items plus the 20 newest Radio-Browser stations (11 to 30)
	var browsers []BrowserStation
	for _, rs := range list {
		if rs.Browser != nil {
			browsers = append(browsers, *rs.Browser)
		}
	}
	if len(browsers) != browserLastMax-itemCount {
		t.Fatalf("Radio-Browser last streams = %d, want %d", len(browsers), browserLastMax-itemCount)
	}
	if browsers[0].UUID != browserID(browserCount) || browsers[len(browsers)-1].UUID != browserID(browserCount-browserLastMax+itemCount+1) {
		t.Errorf("kept the wrong Radio-Browser streams: first %s, last %s", browsers[0].UUID, browsers[len(browsers)-1].UUID)
	}

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM last_streams WHERE radio_id = ?`, rd.ID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != browserLastMax {
		t.Fatalf("last streams of the radio = %d, want the quota %d", total, browserLastMax)
	}
}

// The last streams list stations and podcasts of the radio next to Radio-Browser stations, newest first.
func TestLastStreamsListItemsAndBrowserStations(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rd := newRadio(t, s)
	if err := s.UpsertBrowserStations(ctx, []BrowserStation{
		{UUID: browserID(1), Name: "Browser", URL: "https://example.com/b", FetchedAt: 1},
	}); err != nil {
		t.Fatal(err)
	}
	station, err := s.CreateItem(ctx, rd.ID, ItemInput{Kind: KindStation, Type: "radio", Name: "Own", URL: "https://example.com/o"})
	if err != nil {
		t.Fatal(err)
	}
	pod, err := s.CreateItem(ctx, rd.ID, ItemInput{Kind: KindPodcast, Type: "rss", Name: "Show", URL: "https://example.com/feed.xml"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddLastStream(ctx, rd.ID, browserID(1), 10); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLastItemStream(ctx, rd.ID, station.ID, 20); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLastItemStream(ctx, rd.ID, pod.ID, 30); err != nil {
		t.Fatal(err)
	}

	list, err := s.ListLastStreams(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("last streams = %d, want 3", len(list))
	}
	if list[0].Item == nil || list[0].Item.ID != pod.ID || list[0].Item.Kind != KindPodcast || list[0].Item.Name != "Show" {
		t.Errorf("newest = %+v, want the podcast", list[0])
	}
	if list[1].Item == nil || list[1].Item.ID != station.ID || list[1].Item.URL != "https://example.com/o" || list[1].Item.Type != "radio" {
		t.Errorf("second = %+v, want the station", list[1])
	}
	if list[2].Browser == nil || list[2].Browser.UUID != browserID(1) || list[2].Item != nil {
		t.Errorf("oldest = %+v, want the Radio-Browser station", list[2])
	}
}
