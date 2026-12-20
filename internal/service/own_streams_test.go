package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/outbound"
	"kimb-technologies.eu/radio-api/internal/ownstreams"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/store"
)

// streamList is an own streams list: a live station with a proxy, a live station with a logo, a file that is not
// live and proxied, a file that is not live with a broken URL.
const streamList = `[
	{"name":"Zeta live","url":"http://stream.test/zeta.m3u","live":true,"proxy":true},
	{"name":"Alpha file","url":"https://stream.test/alpha.mp3","live":false,"proxy":false,"logo":"https://stream.test/alpha.png"},
	{"name":"Broken","url":"ftp://stream.test/broken.mp3","live":false},
	{"name":"Beta live","url":"https://stream.test/beta.m3u","live":true,"logo":"https://stream.test/beta.png"}
]`

// withOwnStreams restarts the service of the fixture with the own streams served as the JSON list body with the
// status. It returns the number of requests the fake list server got.
func (f *fixture) withOwnStreams(t *testing.T, status int, body string) *int {
	t.Helper()
	hits := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)

	client := outbound.NewClient(true) // the fake servers run on localhost
	now := func() time.Time { return time.Unix(1_700_000_000, 0) }
	f.svc = New(Options{
		Store:       f.st,
		Client:      client,
		Podcasts:    podcast.NewLoader(client, time.Minute),
		Browser:     browser.New(client),
		Tracker:     playback.NewTracker(f.st, now),
		Streams:     ownstreams.NewLoader(srv.URL+"/streams.json", client, time.Minute),
		CacheExpire: time.Minute,
		Now:         now,
	})
	return hits
}

// rootEntry returns the root entry with the name, or false.
func (f *fixture) rootEntry(rd store.Radio, name string) (Entry, bool) {
	f.t.Helper()
	root, err := f.svc.Root(f.ctx, rd)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, e := range root.Entries {
		if e.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}

func TestOwnStreamsOffAreNotInTheTree(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if _, ok := f.rootEntry(rd, "Stream"); ok {
		t.Error("the Stream directory is in the root with STREAM_JSON off")
	}
	l, err := f.svc.OwnStreams(f.ctx, rd)
	if err != nil || len(l.Entries) != 0 {
		t.Errorf("OwnStreams with STREAM_JSON off = %v, %v; want no entries", l.Entries, err)
	}
	if _, err := f.svc.StreamOf(f.ctx, rd, StreamID{Kind: StreamOwn, ID: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("StreamOf own 1 with STREAM_JSON off: %v, want ErrNotFound", err)
	}
}

func TestOwnStreamsListingAndTheRoot(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	hits := f.withOwnStreams(t, http.StatusOK, streamList)

	dir, ok := f.rootEntry(rd, "Stream")
	if !ok || dir.Kind != EntryDir || dir.Place.Kind != PlaceOwnStreams {
		t.Fatalf("root entry Stream = %+v, %v; want a directory to the own streams", dir, ok)
	}

	l, err := f.svc.OwnStreams(f.ctx, rd)
	if err != nil {
		t.Fatal(err)
	}
	// the episodes (not live) come first, by ID, then the stations by name, as the legacy app sorts them
	if got, want := names(l.Entries), []string{"Alpha file", "(url invalid!)Broken", "Beta live", "Zeta live"}; !equal(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	byName := map[string]Entry{}
	for _, e := range l.Entries {
		byName[e.Name] = e
	}

	file := byName["Alpha file"]
	if file.Kind != EntryEpisode || file.Place.Kind != PlaceStation || file.Place.ID != 2 || file.Place.Episode != 0 {
		t.Errorf("not live: %+v, want an episode of the place of stream 2 with no number", file)
	}
	if file.Stream != (Link{URL: "https://stream.test/alpha.mp3"}) {
		t.Errorf("not live, not proxied: link = %+v, want its URL", file.Stream)
	}
	if file.Logo != (Image{URL: "https://stream.test/alpha.png"}) {
		t.Errorf("logo = %+v, want its outside URL (the image cache is off)", file.Logo)
	}

	live := byName["Zeta live"]
	if live.Kind != EntryStation || live.Place.Kind != PlaceStation || live.Place.ID != 1 {
		t.Errorf("live: %+v, want a station of the place of stream 1", live)
	}
	if live.Stream != (Link{RadioID: rd.ID, StreamID: "1"}) {
		t.Errorf("proxied live: link = %+v, want the stream route of stream 1 of the radio", live.Stream)
	}

	if broken := byName["(url invalid!)Broken"]; broken.Stream != (Link{}) {
		t.Errorf("broken entry: link = %+v, want none", broken.Stream)
	}
	if *hits != 1 {
		t.Errorf("the list was fetched %d times, want once", *hits)
	}

	// the own streams are not recorded in Recent
	recent, err := f.svc.Recent(f.ctx, rd)
	if err != nil || len(recent.Entries) != 0 {
		t.Errorf("Recent after listing = %v, %v; want none", recent.Entries, err)
	}
}

func TestOwnStreamPlayDecisions(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	f.withOwnStreams(t, http.StatusOK, streamList)

	got, err := f.svc.StreamOf(f.ctx, rd, StreamID{Kind: StreamOwn, ID: 1})
	if err != nil || got != (Stream{URL: "http://stream.test/zeta.m3u", Proxy: true}) {
		t.Errorf("proxied own stream = %+v, %v; want its URL, proxied", got, err)
	}
	got, err = f.svc.StreamOf(f.ctx, rd, StreamID{Kind: StreamOwn, ID: 2})
	if err != nil || got != (Stream{URL: "https://stream.test/alpha.mp3"}) {
		t.Errorf("own stream not proxied = %+v, %v; want its URL", got, err)
	}
	// 0 and 999 are not in the list, 3 has an invalid URL: none of them plays
	for _, id := range []int{0, 3, 999} {
		if _, err := f.svc.StreamOf(f.ctx, rd, StreamID{Kind: StreamOwn, ID: id}); !errors.Is(err, ErrNotFound) {
			t.Errorf("own stream %d: %v, want ErrNotFound", id, err)
		}
	}
}

func TestOwnStreamDetailIsNotRecorded(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	f.withOwnStreams(t, http.StatusOK, streamList)

	d, err := f.svc.Station(f.ctx, rd, 4, true)
	if err != nil {
		t.Fatal(err)
	}
	if d.Prev.Kind != PlaceOwnStreams {
		t.Errorf("previous page = %+v, want the own streams", d.Prev)
	}
	if d.Entry.Kind != EntryStation || d.Entry.Name != "Beta live" || d.Entry.Logo.URL != "https://stream.test/beta.png" {
		t.Errorf("detail of live stream 4 = %+v", d.Entry)
	}
	recent, err := f.svc.Recent(f.ctx, rd)
	if err != nil || len(recent.Entries) != 0 {
		t.Errorf("Recent after playing an own stream = %v, %v; want none", recent.Entries, err)
	}

	d, err = f.svc.Station(f.ctx, rd, 2, false)
	if err != nil || d.Entry.Kind != EntryEpisode || d.Entry.Place.Episode != 0 {
		t.Errorf("detail of the stream that is not live = %+v, %v; want an episode without a number", d.Entry, err)
	}
	if _, err := f.svc.Station(f.ctx, rd, 42, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown own stream: %v, want ErrNotFound", err)
	}
}

func TestOwnStreamLogoIsTheImageSource(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	f.withOwnStreams(t, http.StatusOK, streamList)

	src, err := f.svc.imageSource(f.ctx, rd, StreamID{Kind: StreamOwn, ID: 4})
	if err != nil || src != "https://stream.test/beta.png" {
		t.Errorf("imageSource of own stream 4 = %q, %v; want its logo", src, err)
	}
	if _, err := f.svc.imageSource(f.ctx, rd, StreamID{Kind: StreamOwn, ID: 77}); !errors.Is(err, ErrNotFound) {
		t.Errorf("imageSource of an unknown own stream: %v, want ErrNotFound", err)
	}
}

func TestOwnStreamsFailedListIsEmptyAndRootStays(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	hits := f.withOwnStreams(t, http.StatusInternalServerError, "")

	if _, ok := f.rootEntry(rd, "Stream"); !ok {
		t.Error("the Stream directory is missing although STREAM_JSON is set")
	}
	l, err := f.svc.OwnStreams(f.ctx, rd)
	if err != nil || len(l.Entries) != 0 {
		t.Errorf("OwnStreams after a failed list = %v, %v; want none and no error (it is logged)", l.Entries, err)
	}
	if _, err := f.svc.OwnStreams(f.ctx, rd); err != nil {
		t.Fatal(err)
	}
	if *hits != 1 {
		t.Errorf("a failed list was fetched %d times, want once within the lifetime", *hits)
	}
}
