package radioapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/ownstreams"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// newStreamsCore returns a Core whose service has the own streams served as the JSON list body (empty body and
// no list when list is "off").
func newStreamsCore(t *testing.T, list string) (*Core, store.Radio) {
	t.Helper()
	fakeList := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, list)
	}))
	t.Cleanup(fakeList.Close)
	fakeBrowser := httptest.NewServer(fakeRadioBrowser())
	t.Cleanup(fakeBrowser.Close)
	oldURL := browser.DefaultURL
	browser.DefaultURL = fakeBrowser.URL
	t.Cleanup(func() { browser.DefaultURL = oldURL })

	st, err := store.Open(filepath.Join(t.TempDir(), "radio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	mac := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rd, err := st.RegisterRadio(context.Background(), &mac, nil)
	if err != nil {
		t.Fatal(err)
	}

	client := fakeList.Client()
	now := func() time.Time { return time.Unix(1_700_000_000, 0) }
	svc := service.New(service.Options{
		Store:       st,
		Client:      client,
		Podcasts:    podcast.NewLoader(client, time.Minute),
		Browser:     browser.New(client),
		Tracker:     playback.NewTracker(st, now),
		Streams:     ownstreams.NewLoader(fakeList.URL, client, time.Minute),
		CacheExpire: time.Minute,
		Now:         now,
	})
	return New(Options{Service: svc}), rd
}

const coreStreams = `[
	{"name":"Live One","url":"https://stream.test/one.m3u","live":true,"proxy":true},
	{"name":"File Two","url":"https://stream.test/two.mp3","live":false}
]`

func TestOwnStreamsAreInTheStartPage(t *testing.T) {
	c, rd := newStreamsCore(t, coreStreams)
	p, err := c.Serve(context.Background(), rd, Request{})
	if err != nil {
		t.Fatal(err)
	}
	var link string
	for _, e := range p.Entries {
		if e.Name == "Stream" {
			link = e.URL
		}
	}
	if link != "list?tid=2" {
		t.Fatalf("Stream directory = %q, want list?tid=2 (entries %v)", link, entryNames(p))
	}
}

func TestOwnStreamsListShowsStationAndEpisode(t *testing.T) {
	c, rd := newStreamsCore(t, coreStreams)
	p, err := c.Serve(context.Background(), rd, Request{Path: "/list", Query: url.Values{"tid": {"2"}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Prev != "?go=initial" {
		t.Errorf("previous = %q, want the start page", p.Prev)
	}
	if len(p.Entries) != 2 {
		t.Fatalf("entries = %v, want 2", entryNames(p))
	}
	// the episode (not live) comes first, then the station
	ep, st := p.Entries[0], p.Entries[1]
	if ep.Kind != KindEpisode || ep.PodcastID != "2" || ep.EpisodeID != 0 || ep.Name != "File Two" {
		t.Errorf("not live entry = %+v, want an episode of stream 2 without a number", ep)
	}
	if st.Kind != KindStation || st.ID != "1" || st.Name != "Live One" {
		t.Errorf("live entry = %+v, want station 1", st)
	}
	if st.URL == "" || ep.URL != "https://stream.test/two.mp3" {
		t.Errorf("urls: live %q, not live %q; want the stream route for the proxied one", st.URL, ep.URL)
	}
}

func TestOwnStreamsPlayByNumber(t *testing.T) {
	c, rd := newStreamsCore(t, coreStreams)
	for _, searchType := range []string{"3", "5"} {
		p, err := c.Serve(context.Background(), rd, Request{Query: url.Values{"sSearchtype": {searchType}, "Search": {"1"}, "play": {""}}})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Entries) != 1 || p.Entries[0].Kind != KindStation || p.Entries[0].Status != StatusPlay || p.Title != "Play Stream" {
			t.Errorf("search %s for 1 = %+v (title %q), want one station to play", searchType, p.Entries, p.Title)
		}
		if p.Prev != "list?tid=2" {
			t.Errorf("previous of the stream = %q, want the own streams", p.Prev)
		}
	}

	p, err := c.Serve(context.Background(), rd, Request{Query: url.Values{"sSearchtype": {"3"}, "Search": {"2"}, "play": {""}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 1 || p.Entries[0].Kind != KindEpisode || p.Entries[0].PodcastID != "2" || p.Entries[0].Status != StatusPlay {
		t.Errorf("search for the stream that is not live = %+v, want an episode to play", p.Entries)
	}

	p, err = c.Serve(context.Background(), rd, Request{Query: url.Values{"sSearchtype": {"3"}, "Search": {"77"}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Error" || len(p.Entries) != 1 || p.Entries[0].Name != "No item found for this ID!" {
		t.Errorf("unknown own stream = %+v (title %q), want the error", p.Entries, p.Title)
	}
}

func TestOwnStreamsEmptyListShowsTheLegacyMessage(t *testing.T) {
	c, rd := newStreamsCore(t, `[]`)
	p, err := c.Serve(context.Background(), rd, Request{Path: "/list", Query: url.Values{"tid": {"2"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 1 || p.Entries[0].Name != "No Stream Items found or error on JSON parse." {
		t.Errorf("empty list = %v, want the legacy message", entryNames(p))
	}
}

func TestOwnStreamsOffIsNoType(t *testing.T) {
	// without STREAM_JSON the service has no own streams: the type is unknown, as the legacy app says
	c, rd := newTestCore(t, fakeRadioBrowser())
	p, err := c.Serve(context.Background(), rd, Request{Path: "/list", Query: url.Values{"tid": {"2"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) == 0 || p.Entries[0].Name != "No item found for this tID or Category!" {
		t.Errorf("tid 2 with STREAM_JSON off = %v, want the unknown-type message", entryNames(p))
	}
	start, err := c.Serve(context.Background(), rd, Request{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range start.Entries {
		if e.Name == "Stream" {
			t.Error("start page has a Stream directory with STREAM_JSON off")
		}
	}
}
