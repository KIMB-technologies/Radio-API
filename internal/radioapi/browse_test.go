package radioapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

const testStationUUID = "11111111-2222-3333-4444-555555555555"

// testFeedXML is a podcast feed with two episodes; the two %s are the enclosure URLs.
const testFeedXML = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>My Show</title>
<item><title>First</title><enclosure url="%s" type="audio/mpeg"/></item>
<item><title>Second</title><enclosure url="%s" type="audio/mpeg"/></item>
</channel></rss>`

// fakeRadioBrowser answers the Radio-Browser paths used by the browse tests.
func fakeRadioBrowser() http.HandlerFunc {
	station := `[{"stationuuid":"` + testStationUUID + `","name":"Jazz FM",` +
		`"url":"http://stream.test/jazz.mp3","country":"Germany","tags":"jazz,swing","favicon":""}]`
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json/countries":
			_, _ = io.WriteString(w, `[{"name":"Germany","iso_3166_1":"DE"}]`)
		case "/json/stations/bytagexact/jazz", "/json/stations/byuuid":
			_, _ = io.WriteString(w, station)
		case "/feed.xml":
			base := "http://" + r.Host
			_, _ = fmt.Fprintf(w, testFeedXML, base+"/a.mp3", base+"/b.mp3")
		default:
			if strings.HasPrefix(r.URL.Path, "/json/url/") {
				_, _ = io.WriteString(w, "{}")
				return
			}
			http.NotFound(w, r)
		}
	}
}

// newTestCore is newTestEnv without the store.
func newTestCore(t *testing.T, browserHandler http.HandlerFunc) (*Core, store.Radio) {
	t.Helper()
	c, _, rd := newTestEnv(t, browserHandler)
	return c, rd
}

// newTestEnv returns a Core with a temporary store, a fake Radio-Browser server
// and a radio with the legacy MAC and RID.
func newTestEnv(t *testing.T, browserHandler http.HandlerFunc) (*Core, *store.Store, store.Radio) {
	t.Helper()
	srv := httptest.NewServer(browserHandler)
	t.Cleanup(srv.Close)

	oldURL := browser.DefaultURL
	browser.DefaultURL = srv.URL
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

	now := func() time.Time { return time.Unix(1_700_000_000, 0) }
	svc := service.New(service.Options{
		Store:       st,
		Client:      srv.Client(),
		Podcasts:    podcast.NewLoader(srv.Client(), time.Minute),
		Browser:     browser.New(srv.Client()),
		Tracker:     playback.NewTracker(st, now),
		CacheExpire: time.Minute,
		Now:         now,
	})
	return New(Options{Service: svc}), st, rd
}

// serveBrowse answers a Radio-Browser request with the given GET parameters.
func serveBrowse(t *testing.T, c *Core, rd store.Radio, query url.Values) Page {
	t.Helper()
	p, err := c.Serve(context.Background(), rd, Request{Path: "/radio-browser", Query: query})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// entryNames returns the names of the entries of a page.
func entryNames(p Page) []string {
	var names []string
	for _, e := range p.Entries {
		names = append(names, e.Name)
	}
	return names
}

func TestBrowseStartMenu(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())

	p := serveBrowse(t, c, rd, url.Values{"by": {"none"}, "term": {"none"}})
	// Directories without a sort key are ordered by name, as the legacy natural sort does.
	want := []string{"Countries", "Languages", "Tags", "Top Click", "Top Vote"}
	if got := entryNames(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("start menu = %v, want %v", got, want)
	}
}

func TestBrowseCountriesShowsISOAndLinksByName(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())

	p := serveBrowse(t, c, rd, url.Values{"by": {"countries"}, "term": {"none"}})
	if len(p.Entries) < 1 {
		t.Fatal("no countries")
	}
	first := p.Entries[0]
	if first.Name != "DE - Germany" {
		t.Errorf("name = %q, want %q", first.Name, "DE - Germany")
	}
	if want := "by=countries&term=Germany"; !strings.Contains(first.URL, want) {
		t.Errorf("url = %q, want it to contain %q", first.URL, want)
	}
}

func TestBrowseTagStationsAndPagination(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())

	p := serveBrowse(t, c, rd, url.Values{"by": {"tags"}, "term": {"jazz"}, "offset": {"50"}})
	if len(p.Entries) < 2 {
		t.Fatalf("entries = %v, want a station and the next page", entryNames(p))
	}
	st := p.Entries[0]
	if st.Kind != KindStation || st.Name != "Jazz FM" {
		t.Errorf("first entry = %v %q, want station Jazz FM", st.Kind, st.Name)
	}
	if p.Prev == "" {
		t.Error("offset 50 has no previous page")
	}
	next := p.Entries[len(p.Entries)-1]
	if next.Name != "Next Page" || !strings.Contains(next.URL, "offset=100") {
		t.Errorf("next entry = %q %q, want Next Page with offset=100", next.Name, next.URL)
	}
}

func TestRecentListsPlayedStreamsNewestFirst(t *testing.T) {
	c, st, rd := newTestEnv(t, fakeRadioBrowser())
	ctx := context.Background()

	own, err := st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Own FM", URL: "http://stream.test/own.mp3",
	})
	if err != nil {
		t.Fatal(err)
	}
	// playing an own station through the radio's play request records it
	play := url.Values{"sSearchtype": {"3"}, "Search": {strconv.Itoa(own.ID)}, "play": {""}}
	if _, err := c.Serve(ctx, rd, Request{Query: play}); err != nil {
		t.Fatal(err)
	}
	// and so does a Radio-Browser station, played after it
	p := newPage(Text{})
	if err := c.playBrowserStation(ctx, rd, &p, browser.StationID(testStationUUID), true); err != nil {
		t.Fatal(err)
	}

	recent, err := c.Serve(ctx, rd, Request{Path: "/recent", Query: url.Values{}})
	if err != nil {
		t.Fatal(err)
	}
	if got := entryNames(recent); !reflect.DeepEqual(got, []string{"Jazz FM", "Own FM"}) {
		t.Fatalf("recent = %v, want the Radio-Browser station (played last) and then the own station", got)
	}
	if recent.Entries[0].ID != browser.StationID(testStationUUID) || recent.Entries[1].ID != strconv.Itoa(own.ID) {
		t.Errorf("recent IDs = %q, %q; want the Radio-Browser ID and the item ID", recent.Entries[0].ID, recent.Entries[1].ID)
	}
	for _, e := range recent.Entries {
		if e.Kind != KindStation || e.Status != StatusInfo {
			t.Errorf("recent entry %q: kind %v status %v, want an info station", e.Name, e.Kind, e.Status)
		}
	}
}

func TestPlayBrowserStationInvalidID(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	ctx := context.Background()

	p := newPage(Text{})
	if err := c.playBrowserStation(ctx, rd, &p, "nonsense", true); err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 1 || p.Entries[0].Name != "Unable to find station by ID!" {
		t.Fatalf("entries = %+v, want the invalid-ID directory", p.Entries)
	}
}

// TestSearchUsesItemIDsAndEpisodeIDs checks the ID scheme: stations and podcasts are found by their item
// ID, episodes by "<podcast ID>X<episode number>", and an unknown ID or a podcast ID as station is an error.
func TestSearchUsesItemIDsAndEpisodeIDs(t *testing.T) {
	c, st, rd := newTestEnv(t, fakeRadioBrowser())
	ctx := context.Background()

	station, err := st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Test FM", URL: "http://stream.test/test.mp3",
	})
	if err != nil {
		t.Fatal(err)
	}
	podcast, err := st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: browser.DefaultURL + "/feed.xml",
	})
	if err != nil {
		t.Fatal(err)
	}
	if station.ID < 1000 || podcast.ID <= station.ID {
		t.Fatalf("item IDs = %d, %d; want increasing IDs from 1000", station.ID, podcast.ID)
	}

	search := func(searchType, value string) Page {
		t.Helper()
		p, err := c.Serve(ctx, rd, Request{Query: url.Values{"sSearchtype": {searchType}, "Search": {value}, "play": {""}}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := search("3", strconv.Itoa(station.ID))
	if len(p.Entries) != 1 || p.Entries[0].Kind != KindStation || p.Entries[0].ID != strconv.Itoa(station.ID) || p.Entries[0].Status != StatusPlay {
		t.Fatalf("station by ID = %+v, want one playing station %d", p.Entries, station.ID)
	}

	p = search("5", strconv.Itoa(podcast.ID)+"X1")
	if len(p.Entries) != 1 || p.Entries[0].Kind != KindEpisode || p.Entries[0].PodcastID != strconv.Itoa(podcast.ID) || p.Entries[0].EpisodeID != 1 {
		t.Fatalf("episode by ID = %+v, want episode 1 of podcast %d", p.Entries, podcast.ID)
	}
	if got := p.Entries[0].URL; got != browser.DefaultURL+"/a.mp3" {
		t.Errorf("episode URL = %q, want the first enclosure", got)
	}

	for _, value := range []string{"999999", strconv.Itoa(podcast.ID)} {
		p = search("3", value)
		if len(p.Entries) != 1 || p.Entries[0].Name != "No item found for this ID!" {
			t.Errorf("search %q = %+v, want the not-found directory", value, p.Entries)
		}
	}
}

// The start page offers Recent, which links to the recent streams, and Radio-Browser has no last stations menu.
func TestStartPageOffersRecent(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p, err := c.Serve(context.Background(), rd, Request{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Entries {
		if e.Name == "Recent" {
			if !strings.HasSuffix(e.URL, "recent") {
				t.Errorf("Recent links to %q, want the recent page", e.URL)
			}
			return
		}
	}
	t.Fatalf("start page = %v, want Recent", entryNames(p))
}
