package radioapi

import (
	"context"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/store"
)

// testFormat is the XML format of the paths, without a writer: the builder does not need one.
var testFormat = Format{
	Prefix: "/xml",
	Item: func(kind Kind, id string, _ bool) string {
		t := "3"
		if kind == KindEpisode {
			t = "5"
		}
		return "/xml/Search.asp?sSearchtype=" + t + "&Search=" + id
	},
}

// testBuilder returns a builder of the XML paths for the radio rd.
func testBuilder(c *Core, rd store.Radio) *Builder {
	return &Builder{core: c, ctx: context.Background(), rd: rd, t: NewText(nil, "en", "http://radio.example/", false), format: testFormat}
}

// must returns the page of a builder call, and panics on an error (a test fails with the panic).
func must(p Page, err error) Page {
	if err != nil {
		panic(err)
	}
	return p
}

func TestRootLinksUseThePrefix(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p := must(testBuilder(c, rd).Root())
	if p.Self != "http://radio.example/xml" {
		t.Errorf("self = %q, want the root of the protocol", p.Self)
	}
	links := map[string]string{}
	for _, e := range p.Entries {
		links[e.Name] = e.URL
	}
	want := map[string]string{
		"Recent":               "http://radio.example/xml/recent",
		"Radio-Browser":        "http://radio.example/xml/radio-browser",
		"GUI-Code: " + rd.Code: "http://radio.example/xml",
		"Radio":                "http://radio.example/xml/stations",
		"Podcast":              "http://radio.example/xml/podcasts",
	}
	for name, link := range want {
		if links[name] != link {
			t.Errorf("%s links to %q, want %q", name, links[name], link)
		}
	}
}

func TestBrowseStartMenu(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p := must(testBuilder(c, rd).Browse("", "", 0))
	// Directories without a sort key are ordered by name, as the legacy natural sort does.
	want := []string{"Countries", "Languages", "Tags", "Top Click", "Top Vote"}
	if got := entryNames(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("start menu = %v, want %v", got, want)
	}
	if p.Entries[0].URL != "http://radio.example/xml/radio-browser/countries" {
		t.Errorf("countries link = %q", p.Entries[0].URL)
	}
}

func TestBrowseCountriesShowsISOAndLinksByName(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p := must(testBuilder(c, rd).Browse("countries", "", 0))
	if len(p.Entries) < 1 {
		t.Fatal("no countries")
	}
	first := p.Entries[0]
	if first.Name != "DE - Germany" {
		t.Errorf("name = %q, want %q", first.Name, "DE - Germany")
	}
	if want := "/xml/radio-browser/countries/Germany"; !strings.HasSuffix(first.URL, want) {
		t.Errorf("url = %q, want it to end with %q", first.URL, want)
	}
}

func TestBrowseTagStationsAndPagination(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p := must(testBuilder(c, rd).Browse("tags", "jazz", 50))
	if len(p.Entries) < 2 {
		t.Fatalf("entries = %v, want a station and the next page", entryNames(p))
	}
	st := p.Entries[0]
	if st.Kind != KindStation || st.Name != "Jazz FM" {
		t.Errorf("first entry = %v %q, want station Jazz FM", st.Kind, st.Name)
	}
	if want := "http://radio.example/xml/radio-browser/tags/jazz"; p.Prev != want {
		t.Errorf("previous = %q, want %q", p.Prev, want)
	}
	next := p.Entries[len(p.Entries)-1]
	if next.Name != "Next Page" || !strings.HasSuffix(next.URL, "/xml/radio-browser/tags/jazz?offset=100") {
		t.Errorf("next entry = %q %q, want Next Page with offset=100", next.Name, next.URL)
	}
}

// A term is one path segment: a slash, a space, an umlaut and an apostrophe are escaped in the link.
func TestBrowseTermIsOneEscapedSegment(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p := must(testBuilder(c, rd).Browse("tags", "a/b c", 0))
	if want := "http://radio.example/xml/radio-browser/tags/a%2Fb%20c"; p.Self != want {
		t.Errorf("self = %q, want %q", p.Self, want)
	}
	p = must(testBuilder(c, rd).Browse("tags", "Côte d'Ivoire", 0))
	if want := "http://radio.example/xml/radio-browser/tags/C%C3%B4te%20d%27Ivoire"; p.Self != want {
		t.Errorf("self = %q, want %q", p.Self, want)
	}
}

func TestBrowseInvalidIsAMessage(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p := must(testBuilder(c, rd).Browse("bogus", "x", 0))
	if len(p.Entries) != 1 || p.Entries[0].Name != msgInvalidBrowse {
		t.Errorf("entries = %v, want the invalid request message", entryNames(p))
	}
}

func TestRecentListsPlayedStreamsNewestFirst(t *testing.T) {
	c, st, rd := newTestEnv(t, fakeRadioBrowser())
	ctx := context.Background()
	b := testBuilder(c, rd)

	own, err := st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Own FM", URL: "http://stream.test/own.mp3",
	})
	if err != nil {
		t.Fatal(err)
	}
	// a station played through the radio's search records it
	must(b.Search(strconv.Itoa(own.ID)))
	// and so does a Radio-Browser station, played after it
	must(b.browserStation(browser.StationID(testStationUUID), true))

	recent := must(b.Recent())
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

// A station played from a Radio-Browser page links back to that page, as the legacy app does.
func TestBrowserStationLinksBackToTheLastBrowse(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	b := testBuilder(c, rd)
	must(b.Browse("tags", "jazz", 0))
	p := must(b.browserStation(browser.StationID(testStationUUID), false))
	if want := "http://radio.example/xml/radio-browser/tags/jazz"; p.Prev != want {
		t.Errorf("previous = %q, want %q", p.Prev, want)
	}
	if len(p.Entries) != 1 || p.Entries[0].Status != StatusFull {
		t.Fatalf("entries = %+v, want the station in full", p.Entries)
	}
}

func TestPlayBrowserStationInvalidID(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p := must(testBuilder(c, rd).browserStation("nonsense", true))
	if len(p.Entries) != 1 || p.Entries[0].Name != msgNoBrowserID {
		t.Fatalf("entries = %+v, want the invalid-ID directory", p.Entries)
	}
}

// The ID scheme: stations and podcasts are found by their item ID, episodes by "<podcast ID>X<episode number>",
// and an unknown ID, or a podcast ID as a station, is not found.
func TestSearchUsesItemIDsAndEpisodeIDs(t *testing.T) {
	c, st, rd := newTestEnv(t, fakeRadioBrowser())
	ctx := context.Background()
	b := testBuilder(c, rd)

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

	p := must(b.Search(strconv.Itoa(station.ID)))
	if len(p.Entries) != 1 || p.Entries[0].Kind != KindStation || p.Entries[0].ID != strconv.Itoa(station.ID) || p.Entries[0].Status != StatusPlay {
		t.Fatalf("station by ID = %+v, want one playing station %d", p.Entries, station.ID)
	}
	if want := "/xml/Search.asp?sSearchtype=3&Search=" + strconv.Itoa(station.ID); !strings.HasSuffix(p.Entries[0].Play, want) {
		t.Errorf("play link = %q, want it to end with %q", p.Entries[0].Play, want)
	}

	p = must(b.Search(strconv.Itoa(podcast.ID) + "X1"))
	if len(p.Entries) != 1 || p.Entries[0].Kind != KindEpisode || p.Entries[0].PodcastID != strconv.Itoa(podcast.ID) || p.Entries[0].EpisodeID != 1 {
		t.Fatalf("episode by ID = %+v, want episode 1 of podcast %d", p.Entries, podcast.ID)
	}
	if got := p.Entries[0].URL; got != browser.DefaultURL+"/a.mp3" {
		t.Errorf("episode URL = %q, want the first enclosure", got)
	}

	for _, value := range []string{"999999", strconv.Itoa(podcast.ID)} {
		p = must(b.Search(value))
		if len(p.Entries) != 1 || p.Entries[0].Name != msgNoItem {
			t.Errorf("search %q = %+v, want the not-found directory", value, p.Entries)
		}
	}
}

// Categories are listed by their ID: the items of a category are only in it.
func TestCategoryItemsOnlyInTheirCategory(t *testing.T) {
	c, st, rd := newTestEnv(t, fakeRadioBrowser())
	ctx := context.Background()
	b := testBuilder(c, rd)

	cat, err := st.CreateCategory(ctx, rd.ID, "Nachrichten", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []store.ItemInput{
		{Kind: store.KindStation, Type: "radio", Name: "In Cat", URL: "http://stream.test/a.mp3", CategoryID: &cat.ID},
		{Kind: store.KindStation, Type: "radio", Name: "Plain", URL: "http://stream.test/b.mp3"},
	} {
		if _, err := st.CreateItem(ctx, rd.ID, in); err != nil {
			t.Fatal(err)
		}
	}

	root := must(b.Section(store.KindStation))
	if !hasEntry(root, "Plain") || hasEntry(root, "In Cat") {
		t.Errorf("stations root = %v, want Plain only", entryNames(root))
	}
	var catLink string
	for _, e := range root.Entries {
		if e.Name == cat.Name {
			catLink = e.URL
		}
	}
	if want := "http://radio.example/xml/category/" + strconv.Itoa(cat.ID) + "?type=station"; catLink != want {
		t.Errorf("category link = %q, want %q", catLink, want)
	}

	inCat := must(b.Category(strconv.Itoa(cat.ID), store.KindStation))
	if !hasEntry(inCat, "In Cat") || hasEntry(inCat, "Plain") {
		t.Errorf("category %s = %v, want In Cat only", cat.Name, entryNames(inCat))
	}
}

// A category ID that is not there, or is not a number, is the message of the legacy app for an unknown category.
func TestUnknownCategoryIsAMessage(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	b := testBuilder(c, rd)
	for _, id := range []string{"999", "abc"} {
		p := must(b.Category(id, ""))
		if len(p.Entries) != 1 || p.Entries[0].Name != msgNoCategory {
			t.Errorf("category %q = %v, want the message", id, entryNames(p))
		}
	}
}

// An episode of a podcast that is not there gives an empty page, which says nothing else.
func TestUnknownEpisodeIsEmpty(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	p := must(testBuilder(c, rd).Episode("999999X1", true))
	if len(p.Entries) != 0 {
		t.Errorf("entries = %v, want none", entryNames(p))
	}
	if p.Prev != "http://radio.example/xml/podcast/999999" {
		t.Errorf("previous = %q, want the podcast", p.Prev)
	}
}

func TestNumberOf(t *testing.T) {
	for text, want := range map[string]int{"0012": 12, "1000": 1000} {
		if n, ok := numberOf(text); !ok || n != want {
			t.Errorf("numberOf(%q) = %d, %v; want %d", text, n, ok, want)
		}
	}
	for _, text := range []string{"", "1x", "-1", " 1"} {
		if _, ok := numberOf(text); ok {
			t.Errorf("numberOf(%q) is a number", text)
		}
	}
}

// Own streams: the episode (not live) first, then the station; the Stream directory is in the root.
func TestOwnStreamsAreInTheStartPage(t *testing.T) {
	c, rd := newStreamsCore(t, coreStreams)
	p := must(testBuilder(c, rd).Root())
	var link string
	for _, e := range p.Entries {
		if e.Name == "Stream" {
			link = e.URL
		}
	}
	if want := "http://radio.example/xml/own-streams"; link != want {
		t.Fatalf("Stream directory = %q, want %q (entries %v)", link, want, entryNames(p))
	}
}

func TestOwnStreamsListShowsStationAndEpisode(t *testing.T) {
	c, rd := newStreamsCore(t, coreStreams)
	p := must(testBuilder(c, rd).OwnStreams())
	if p.Prev != "http://radio.example/xml" {
		t.Errorf("previous = %q, want the start page", p.Prev)
	}
	if len(p.Entries) != 2 {
		t.Fatalf("entries = %v, want 2", entryNames(p))
	}
	ep, st := p.Entries[1], p.Entries[0]
	if ep.Kind != KindEpisode || ep.PodcastID != "2" || ep.EpisodeID != 0 || ep.Name != "File Two" {
		t.Errorf("not live entry = %+v, want an episode of stream 2 without a number", ep)
	}
	if st.Kind != KindStation || st.ID != "1" || st.Name != "Live One" {
		t.Errorf("live entry = %+v, want station 1", st)
	}
	if st.URL == "" || ep.URL != "https://stream.test/two.mp3" {
		t.Errorf("urls: live %q, not live %q; want the stream route for the proxied one", st.URL, ep.URL)
	}
	if want := "http://radio.example/xml/Search.asp?sSearchtype=5&Search=2"; ep.Page != want {
		t.Errorf("episode page = %q, want %q", ep.Page, want)
	}
}

func TestOwnStreamsPlayByNumber(t *testing.T) {
	c, rd := newStreamsCore(t, coreStreams)
	b := testBuilder(c, rd)

	p := must(b.Search("1"))
	if len(p.Entries) != 1 || p.Entries[0].Kind != KindStation || p.Entries[0].Status != StatusPlay || p.Title != "Play Stream" {
		t.Errorf("search for 1 = %+v (title %q), want one station to play", p.Entries, p.Title)
	}
	if p.Prev != "http://radio.example/xml/own-streams" {
		t.Errorf("previous of the stream = %q, want the own streams", p.Prev)
	}

	p = must(b.Search("2"))
	if len(p.Entries) != 1 || p.Entries[0].Kind != KindEpisode || p.Entries[0].PodcastID != "2" || p.Entries[0].Status != StatusPlay {
		t.Errorf("search for the stream that is not live = %+v, want an episode to play", p.Entries)
	}

	p = must(b.Search("77"))
	if p.Title != "Error" || len(p.Entries) != 1 || p.Entries[0].Name != msgNoItem {
		t.Errorf("unknown own stream = %+v (title %q), want the error", p.Entries, p.Title)
	}
}

// The episode path of a non-live own stream is an own stream, not an episode of a podcast.
func TestEpisodeRouteOfAnOwnStream(t *testing.T) {
	c, rd := newStreamsCore(t, coreStreams)
	p := must(testBuilder(c, rd).Episode("2", false))
	if len(p.Entries) != 1 || p.Entries[0].Kind != KindEpisode || p.Entries[0].PodcastID != "2" || p.Entries[0].EpisodeID != 0 {
		t.Errorf("episode 2 = %+v, want the own stream that is not live", p.Entries)
	}
	p = must(testBuilder(c, rd).Episode("1000", false))
	if len(p.Entries) != 1 || p.Entries[0].Name != msgNoItem {
		t.Errorf("episode 1000 = %+v, want not found (a station ID is no episode)", p.Entries)
	}
}

func TestOwnStreamsEmptyListShowsTheLegacyMessage(t *testing.T) {
	c, rd := newStreamsCore(t, `[]`)
	p := must(testBuilder(c, rd).OwnStreams())
	if len(p.Entries) != 1 || p.Entries[0].Name != msgNoStreams {
		t.Errorf("empty list = %v, want the legacy message", entryNames(p))
	}
}

func TestOwnStreamsOffHasNoStreamDirectory(t *testing.T) {
	// without STREAM_JSON the service has no own streams
	c, rd := newTestCore(t, fakeRadioBrowser())
	b := testBuilder(c, rd)
	p := must(b.OwnStreams())
	if len(p.Entries) != 1 || p.Entries[0].Name != msgNoStreams {
		t.Errorf("own streams with STREAM_JSON off = %v, want the message", entryNames(p))
	}
	root := must(b.Root())
	for _, e := range root.Entries {
		if e.Name == "Stream" {
			t.Error("start page has a Stream directory with STREAM_JSON off")
		}
	}
}

// hasEntry reports whether a page has an entry with the name.
func hasEntry(p Page, name string) bool {
	for _, e := range p.Entries {
		if e.Name == name {
			return true
		}
	}
	return false
}

func TestOffsetOf(t *testing.T) {
	for query, want := range map[string]int{
		"": 0, "0": 0, "150": 150, "-50": 0, "x": 0, "1000001": maxOffset,
		"9223372036854775808": maxOffset, "99999999999999999999999999": maxOffset,
	} {
		if got := OffsetOf(httptest.NewRequest("GET", "/xml/radio-browser?offset="+query, nil)); got != want {
			t.Errorf("offset %q = %d, want %d", query, got, want)
		}
	}
}
