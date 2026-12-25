package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/store"
)

// jazzID is the station ID (32 hex digits) of the Radio-Browser station jazzUUID.
var jazzID = browser.StationID(jazzUUID)

// station creates a station of rd, in the category catID (0 for none).
func (f *fixture) station(rd store.Radio, name string, catID int) store.Item {
	f.t.Helper()
	in := store.ItemInput{Kind: store.KindStation, Type: "radio", Name: name, URL: "http://stream.test/" + name + ".mp3"}
	if catID != 0 {
		in.CategoryID = &catID
	}
	it, err := f.svc.CreateItem(f.ctx, rd, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return it
}

// category creates a category of rd and returns its ID.
func (f *fixture) category(rd store.Radio, name string, favorite bool) int {
	f.t.Helper()
	c, err := f.st.CreateCategory(f.ctx, rd.ID, name, favorite)
	if err != nil {
		f.t.Fatal(err)
	}
	return c.ID
}

// names returns the names of the entries, in order.
func names(es []Entry) []string {
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, e.Name)
	}
	return out
}

func TestRootFollowsTheLegacySortOrder(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	jazz := f.category(rd, "Jazz", true)
	rock := f.category(rd, "Rock", false)
	f.station(rd, "Alpha", jazz)
	f.station(rd, "Zeta", 0)
	if _, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: f.feedURL(), CategoryID: &rock}); err != nil {
		t.Fatal(err)
	}

	root, err := f.svc.Root(f.ctx, rd)
	if err != nil {
		t.Fatal(err)
	}
	// favorites first, then the directories by name, the GUI code last; Rock is not a favorite
	want := []string{"Jazz", "Podcast", "Radio", "Radio-Browser", "Recent", "GUI-Code: " + rd.Code}
	if got := names(root.Entries); !equal(got, want) {
		t.Fatalf("root names = %v, want %v", got, want)
	}
	if root.Entries[0].Place != (Place{Kind: PlaceCategory, ID: jazz, Name: "Jazz"}) {
		t.Errorf("favorite place = %+v", root.Entries[0].Place)
	}
	if !root.Entries[len(root.Entries)-1].Last {
		t.Error("GUI code entry is not the last one")
	}

	sec, err := f.svc.Section(f.ctx, rd, store.KindStation)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(sec.Entries); !equal(got, []string{"Jazz", "Zeta"}) {
		t.Errorf("station section = %v, want the category and the uncategorized station", got)
	}
	if sec.Prev.Kind != PlaceRoot {
		t.Errorf("station section prev = %+v, want the root", sec.Prev)
	}

	cat, err := f.svc.Category(f.ctx, rd, jazz, store.KindStation)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(cat.Entries); !equal(got, []string{"Alpha"}) || cat.Prev != (Place{Kind: PlaceSection, Type: store.KindStation}) {
		t.Errorf("typed category = %v, prev %+v", got, cat.Prev)
	}
	fav, err := f.svc.Category(f.ctx, rd, jazz, "")
	if err != nil {
		t.Fatal(err)
	}
	if fav.Prev.Kind != PlaceRoot || !fav.Entries[0].Favorite {
		t.Errorf("favorite category prev = %+v, favorite = %v; want the root", fav.Prev, fav.Entries[0].Favorite)
	}

	pods, err := f.svc.Section(f.ctx, rd, store.KindPodcast)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(pods.Entries); !equal(got, []string{"Rock"}) {
		t.Errorf("podcast section = %v, want the category Rock only", got)
	}
	if _, err := f.svc.Category(f.ctx, rd, 999, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown category: err = %v, want ErrNotFound", err)
	}
}

func TestPodcastViewUnreadAndTheListeningStep(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	rock := f.category(rd, "Rock", false)
	show, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: f.feedURL(), CategoryID: &rock})
	if err != nil {
		t.Fatal(err)
	}

	list, err := f.svc.PodcastView(f.ctx, rd, show.ID)
	if err != nil {
		t.Fatal(err)
	}
	if list.Prev != (Place{Kind: PlaceCategory, Type: store.KindPodcast, ID: rock, Name: "Rock"}) {
		t.Errorf("prev = %+v, want the category of podcasts", list.Prev)
	}
	if len(list.Entries) != 2 || !list.Entries[0].Unread || !list.Entries[1].Unread {
		t.Fatalf("episodes = %+v, want two unread", list.Entries)
	}
	if list.Entries[0].Place != (Place{Kind: PlaceEpisode, ID: show.ID, Episode: 1}) || list.Entries[0].Title != "First" {
		t.Errorf("first episode = %+v", list.Entries[0])
	}

	// opening an episode reads it and records the podcast in Recent
	detail, err := f.svc.Episode(f.ctx, rd, show.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Prev != (Place{Kind: PlacePodcast, ID: show.ID}) || detail.Entry.Title != "First" || detail.Entry.Stream.URL == "" {
		t.Errorf("episode detail = %+v", detail)
	}
	recent, err := f.svc.Recent(f.ctx, rd)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent.Entries) != 1 || recent.Entries[0].Kind != EntryPodcast {
		t.Fatalf("recent = %+v, want the podcast", recent.Entries)
	}

	// showing the list again reverts the started episode while its window is open
	list, err = f.svc.PodcastView(f.ctx, rd, show.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !list.Entries[0].Unread || !list.Entries[1].Unread {
		t.Errorf("after the listing both episodes should be unread, got %+v", list.Entries)
	}

	station := f.station(rd, "Radio", 0)
	if _, err := f.svc.PodcastView(f.ctx, rd, station.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("station as podcast: err = %v, want ErrNotFound", err)
	}
}

func TestStationDetailRecordsOnlyWhenAsked(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "cccccccccccccccccccccccccccccccc")
	jazz := f.category(rd, "Jazz", false)
	alpha := f.station(rd, "Alpha", jazz)

	d, err := f.svc.Station(f.ctx, rd, alpha.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if d.Prev != (Place{Kind: PlaceCategory, Type: store.KindStation, ID: jazz, Name: "Jazz"}) || d.Entry.Stream.URL != alpha.URL {
		t.Errorf("detail = %+v", d)
	}
	if recent, _ := f.svc.Recent(f.ctx, rd); len(recent.Entries) != 0 {
		t.Fatalf("a detail without record changed Recent: %v", names(recent.Entries))
	}

	if _, err := f.svc.Station(f.ctx, rd, alpha.ID, true); err != nil {
		t.Fatal(err)
	}
	beta := f.station(rd, "Beta", 0)
	if _, err := f.svc.Station(f.ctx, rd, beta.ID, true); err != nil {
		t.Fatal(err)
	}
	recent, err := f.svc.Recent(f.ctx, rd)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(recent.Entries); !equal(got, []string{"Beta", "Alpha"}) {
		t.Errorf("recent = %v, want the newest first", got)
	}
	if recent.Entries[0].Place != (Place{Kind: PlaceStation, ID: beta.ID}) {
		t.Errorf("recent place = %+v", recent.Entries[0].Place)
	}
}

func TestRadioBrowserStationDetailAndRecent(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "dddddddddddddddddddddddddddddddd")
	d, err := f.svc.RadioBrowserStation(f.ctx, rd, jazzUUID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Prev != (Place{Kind: PlaceBrowse}) || d.Entry.Place.UUID != jazzID || d.Entry.Stream.URL != "http://stream.test/jazz.mp3" {
		t.Errorf("detail = %+v", d)
	}
	recent, err := f.svc.Recent(f.ctx, rd)
	if err != nil || len(recent.Entries) != 1 || recent.Entries[0].Place.UUID != jazzID {
		t.Fatalf("recent = %+v, %v", recent.Entries, err)
	}
}

func TestBrowseOverviewMenusAndPages(t *testing.T) {
	f := newFixture(t)

	over, err := f.svc.Browse(f.ctx, store.Radio{ID: 1}, "", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(over.Entries); !equal(got, []string{"Countries", "Languages", "Tags", "Top Click", "Top Vote"}) || over.Prev.Kind != PlaceRoot {
		t.Fatalf("overview = %v, prev %+v", got, over.Prev)
	}
	if over.Entries[0].Place != (Place{Kind: PlaceBrowse, By: "countries"}) {
		t.Errorf("countries menu place = %+v", over.Entries[0].Place)
	}

	countries, err := f.svc.Browse(f.ctx, store.Radio{ID: 1}, "countries", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if countries.Prev.Kind != PlaceBrowse || countries.Prev.By != "" || countries.Entries[0].Name != "DE - Germany" || countries.Entries[1].Name != "Next Page" {
		t.Fatalf("countries = %+v", countries)
	}
	if countries.Entries[0].Place != (Place{Kind: PlaceBrowse, By: "countries", Term: "Germany"}) {
		t.Errorf("country place = %+v", countries.Entries[0].Place)
	}

	states, err := f.svc.Browse(f.ctx, store.Radio{ID: 1}, "countries", "Germany", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(states.Entries); !equal(got, []string{"All States", "Berlin", "Next Page"}) {
		t.Errorf("states = %v", got)
	}
	if states.Prev != (Place{Kind: PlaceBrowse, By: "countries"}) {
		t.Errorf("states prev = %+v", states.Prev)
	}

	tags, err := f.svc.Browse(f.ctx, store.Radio{ID: 1}, "tags", "jazz", 50)
	if err != nil {
		t.Fatal(err)
	}
	if tags.Prev != (Place{Kind: PlaceBrowse, By: "tags", Term: "jazz", Offset: 0}) {
		t.Errorf("second page prev = %+v", tags.Prev)
	}
	if got := names(tags.Entries); !equal(got, []string{"Jazz FM", "Next Page"}) {
		t.Errorf("tags page = %v", got)
	}
	if last := tags.Entries[len(tags.Entries)-1]; last.Place != (Place{Kind: PlaceBrowse, By: "tags", Term: "jazz", Offset: 100}) || !last.Last {
		t.Errorf("next page = %+v", last)
	}
	if tags.Entries[0].Place != (Place{Kind: PlaceStation, UUID: jazzID}) {
		t.Errorf("station place = %+v", tags.Entries[0].Place)
	}

	if _, err := f.svc.Browse(f.ctx, store.Radio{ID: 1}, "foo", "", 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown list: err = %v, want ErrInvalid", err)
	}
	if _, err := f.svc.Browse(f.ctx, store.Radio{ID: 1}, "", "x", 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("term without list: err = %v, want ErrInvalid", err)
	}
}

// equal reports whether two string lists are the same.
func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestRadioBrowserStationOfAPlaylist: a Radio-Browser station whose address is a playlist is played at the
// address Radio-Browser found in it, when the radio opens it and through the stream route.
func TestRadioBrowserStationOfAPlaylist(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"stationuuid":"`+jazzUUID+`","name":"Jazz FM","url":"http://stream.test/jazz.m3u","url_resolved":"http://stream.test/jazz.mp3"}]`)
	}))
	defer srv.Close()
	browser.DefaultURL = srv.URL // newFixture restores it
	f.svc.browser = browser.New(srv.Client())

	const want = "http://stream.test/jazz.mp3"
	d, err := f.svc.RadioBrowserStation(f.ctx, rd, jazzUUID)
	if err != nil || d.Entry.Stream.URL != want {
		t.Errorf("detail: stream %q, err %v; want %q", d.Entry.Stream.URL, err, want)
	}
	s, err := f.svc.StreamOf(f.ctx, rd, StreamID{Kind: StreamBrowser, UUID: jazzID})
	if err != nil || s.URL != want {
		t.Errorf("stream route: %q, err %v; want %q", s.URL, err, want)
	}
}
