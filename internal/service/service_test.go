package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// feedXML is an RSS feed with two episodes; the two %s are the enclosure URLs.
const feedXML = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>My Show</title>
<item><title>First</title><enclosure url="%s" type="audio/mpeg"/></item>
<item><title>Second</title><enclosure url="%s" type="audio/mpeg"/></item>
</channel></rss>`

// jazzUUID is the Radio-Browser station the fake server answers with.
const jazzUUID = "11111111-2222-3333-4444-555555555555"

// stationJSON is a Radio-Browser answer with the station jazzUUID.
const stationJSON = `[{"stationuuid":"` + jazzUUID + `","name":"Jazz FM","url":"http://stream.test/jazz.mp3","favicon":"","country":"DE","tags":"jazz"}]`

// fixture is a service on a temporary store, with a fake podcast host and Radio-Browser.
type fixture struct {
	t        *testing.T
	st       *store.Store
	svc      *Service
	srv      *httptest.Server
	browsed  atomic.Int32 // Radio-Browser requests that reached the fake server
	owner    store.User
	outsider store.User
	ctx      context.Context
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, ctx: context.Background()}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/feed.xml":
			fmt.Fprintf(w, feedXML, base+"/a.mp3", base+"/b.mp3")
		case "/json/stations/byuuid", "/json/stations/search":
			f.browsed.Add(1)
			fmt.Fprint(w, stationJSON)
		case "/json/countries":
			fmt.Fprint(w, `[{"name":"Germany","iso_3166_1":"DE"}]`)
		case "/json/states/Germany/":
			fmt.Fprint(w, `[{"name":"Berlin"}]`)
		default:
			switch {
			case strings.HasPrefix(r.URL.Path, "/json/stations/"):
				fmt.Fprint(w, stationJSON)
			case r.URL.Path == "/json/tags", r.URL.Path == "/json/languages":
				fmt.Fprint(w, `[{"name":"jazz","iso_3166_1":""}]`)
			default:
				http.NotFound(w, r)
			}
		}
	}))
	t.Cleanup(f.srv.Close)

	oldURL := browser.DefaultURL
	browser.DefaultURL = f.srv.URL
	t.Cleanup(func() { browser.DefaultURL = oldURL })

	st, err := store.Open(filepath.Join(t.TempDir(), "service.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f.st = st

	client := outbound.NewClient(true) // the fake servers run on localhost
	now := func() time.Time { return time.Unix(1_700_000_000, 0) }
	f.svc = New(Options{
		Store:       st,
		Client:      client,
		Podcasts:    podcast.NewLoader(client, time.Minute),
		Browser:     browser.New(client),
		Tracker:     NewTracker(st, now),
		CacheExpire: time.Minute,
		Now:         now,
	})

	f.owner, err = st.CreateUser(f.ctx, "owner", "hash", false)
	if err != nil {
		t.Fatal(err)
	}
	f.outsider, err = st.CreateUser(f.ctx, "outsider", "hash", false)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// claimed returns a radio of user, identified by a MAC address.
func (f *fixture) claimed(user store.User, mac string) store.Radio {
	f.t.Helper()
	rd, err := f.st.RegisterRadio(f.ctx, &mac, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	rd, err = f.st.ClaimRadio(f.ctx, user.ID, rd.Code)
	if err != nil {
		f.t.Fatal(err)
	}
	return rd
}

// feedURL returns the address of the fake podcast feed.
func (f *fixture) feedURL() string {
	return f.srv.URL + "/feed.xml"
}

func TestUserRadioHidesOtherUsersRadios(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")

	if _, err := f.svc.UserRadio(f.ctx, f.owner, rd.ID); err != nil {
		t.Fatalf("owner: %v", err)
	}
	if _, err := f.svc.UserRadio(f.ctx, f.outsider, rd.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outsider: err = %v, want ErrNotFound", err)
	}
	admin := store.User{ID: f.outsider.ID, IsAdmin: true}
	if _, err := f.svc.UserRadio(f.ctx, admin, rd.ID); err != nil {
		t.Fatalf("admin: %v", err)
	}
}

func TestMergedRadioSharesItemsAndCategoriesAndIsReadOnly(t *testing.T) {
	f := newFixture(t)
	target := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	merged := f.claimed(f.owner, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")

	cat, err := f.svc.CreateCategory(f.ctx, target, "News", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateItem(f.ctx, target, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Radio One", URL: "http://stream.test/one.mp3", CategoryID: &cat.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetMerge(f.ctx, merged, target.Code, f.owner); err != nil {
		t.Fatal(err)
	}

	items, err := f.svc.Items(f.ctx, merged, "")
	if err != nil || len(items) != 1 || items[0].Name != "Radio One" {
		t.Fatalf("merged items = %+v, %v; want the target's station", items, err)
	}
	cats, err := f.svc.Categories(f.ctx, merged)
	if err != nil || len(cats) != 1 || cats[0].Name != "News" {
		t.Fatalf("merged categories = %+v, %v; want the target's category", cats, err)
	}
	if _, err := f.svc.CreateItem(f.ctx, merged, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Mine", URL: "http://stream.test/m.mp3",
	}); !errors.Is(err, ErrConflict) {
		t.Errorf("create item on merged radio: err = %v, want ErrConflict", err)
	}
	if _, err := f.svc.CreateCategory(f.ctx, merged, "Other", false); !errors.Is(err, ErrConflict) {
		t.Errorf("create category on merged radio: err = %v, want ErrConflict", err)
	}
}

func TestSetMergeOnlyToOwnRadios(t *testing.T) {
	f := newFixture(t)
	foreign := f.claimed(f.outsider, "cccccccccccccccccccccccccccccccc")
	mine := f.claimed(f.owner, "dddddddddddddddddddddddddddddddd")

	// a radio of another user answers like an unknown code, so that its existence is not revealed
	if err := f.svc.SetMerge(f.ctx, mine, foreign.Code, f.owner); !errors.Is(err, ErrInvalid) {
		t.Fatalf("merge into another user's radio: err = %v, want ErrInvalid", err)
	}
}

func TestItemKindsAndPlayDecisions(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee")

	station, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Radio", URL: "http://stream.test/r.mp3", Proxy: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if station.ID < 1000 {
		t.Fatalf("item ID = %d, want at least 1000 (1-999 are own streams)", station.ID)
	}
	nc, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{
		Kind: store.KindStation, Type: NextcloudType, Name: "Cloud", URL: "https://cloud.test/s/x",
	})
	if err != nil {
		t.Fatal(err)
	}
	show, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{
		Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: "http://feed.test/feed.xml",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.Items(f.ctx, rd, "video"); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown kind: err = %v, want ErrInvalid", err)
	}
	if list, _ := f.svc.Items(f.ctx, rd, store.KindPodcast); len(list) != 1 || list[0].ID != show.ID {
		t.Errorf("podcasts = %+v, want only the show", list)
	}

	stream, err := f.svc.StreamOf(f.ctx, rd, StreamID{Kind: StreamStation, ID: station.ID})
	if err != nil || stream.URL != "http://stream.test/r.mp3" || !stream.Proxy {
		t.Errorf("play station = %+v, %v; want its URL, proxied", stream, err)
	}
	if _, err := f.svc.StreamOf(f.ctx, rd, StreamID{Kind: StreamStation, ID: nc.ID}); !errors.Is(err, ErrOtherRoute) {
		t.Errorf("play Nextcloud station: err %v; want ErrOtherRoute", err)
	}
	if _, err := f.svc.StreamOf(f.ctx, rd, StreamID{Kind: StreamStation, ID: show.ID}); !errors.Is(err, ErrInvalid) {
		t.Errorf("play podcast as station: err = %v, want ErrInvalid", err)
	}
}

func TestPodcastEpisodesStateAndErrors(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "ffffffffffffffffffffffffffffffff")

	show, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{
		Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: f.feedURL(),
	})
	if err != nil {
		t.Fatal(err)
	}

	p, err := f.svc.podcast(f.ctx, rd.ID, show.ID)
	if err != nil || len(p.Feed.Episodes) != 2 {
		t.Fatalf("podcast = %+v, %v; want two episodes", p.Feed, err)
	}

	first, err := f.svc.PlayEpisode(f.ctx, rd, show.ID, 1)
	if err != nil || first.Episode.URL != p.Feed.Episodes[0].URL {
		t.Fatalf("play episode 1 = %+v, %v", first, err)
	}
	// the podcast is the last stream of the radio
	recent, err := f.svc.LastStreams(f.ctx, rd)
	if err != nil || len(recent) != 1 || recent[0].Item == nil || recent[0].Item.ID != show.ID {
		t.Fatalf("last streams after an episode = %+v, %v; want the podcast", recent, err)
	}
	if _, err := f.svc.PlayEpisode(f.ctx, rd, show.ID, 2); err != nil {
		t.Fatal(err)
	}
	finished, err := f.st.FinishedURLs(f.ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished[p.Feed.Episodes[0].URL] || !finished[p.Feed.Episodes[1].URL] {
		t.Errorf("finished = %v, want only the second episode (the first was reverted)", finished)
	}

	if err := f.svc.SetFinished(f.ctx, rd, show.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetFinished(f.ctx, rd, show.ID, 1, true); err != nil {
		t.Fatal(err)
	}
	finished, _ = f.st.FinishedURLs(f.ctx, rd.ID)
	if finished[p.Feed.Episodes[1].URL] || !finished[p.Feed.Episodes[0].URL] {
		t.Errorf("after set false and set true, finished = %v", finished)
	}

	if _, err := f.svc.PlayEpisode(f.ctx, rd, show.ID, 9); !errors.Is(err, ErrNotFound) {
		t.Errorf("episode 9: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.PodcastView(f.ctx, rd, 999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown podcast: err = %v, want ErrNotFound", err)
	}
}

func TestPodcastSourceFailureIsUpstream(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "1111111111111111111111111111111a")
	broken, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{
		Kind: store.KindPodcast, Type: "rss", Name: "Broken", URL: "http://127.0.0.1:1/missing.xml",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PodcastView(f.ctx, rd, broken.ID); !errors.Is(err, ErrUpstream) {
		t.Fatalf("unreachable feed: err = %v, want ErrUpstream", err)
	}
}

func TestBrowserAnswersAreCachedAndPlayRecordsLastStream(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "2222222222222222222222222222222b")

	query := SearchQuery("jazz")
	for i := 0; i < 3; i++ {
		if _, err := f.svc.BrowserStations(f.ctx, "stations/search", query); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.browsed.Load(); n != 1 {
		t.Errorf("Radio-Browser requests = %d, want 1 (answers are cached)", n)
	}

	st, err := f.svc.PlayBrowserStation(f.ctx, rd, jazzUUID)
	if err != nil || st.URL != "http://stream.test/jazz.mp3" {
		t.Fatalf("play browser station = %+v, %v", st, err)
	}
	last, err := f.svc.LastStreams(f.ctx, rd)
	if err != nil || len(last) != 1 || last[0].Browser == nil || last[0].Browser.UUID != browser.StationID(jazzUUID) {
		t.Fatalf("last streams = %+v, %v; want the jazz station", last, err)
	}
}

func TestPlayingOwnStationRecordsLastStream(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "3333333333333333333333333333333c")
	other := f.claimed(f.outsider, "4444444444444444444444444444444d")

	it, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Own", URL: "http://stream.test/own.mp3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Station(f.ctx, rd, it.ID, true); err != nil {
		t.Fatalf("play own station: %v", err)
	}
	last, err := f.svc.LastStreams(f.ctx, rd)
	if err != nil || len(last) != 1 || last[0].Item == nil || last[0].Item.ID != it.ID {
		t.Fatalf("last streams = %+v, %v; want the station", last, err)
	}
	if _, err := f.svc.Station(f.ctx, other, it.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("play item of another radio: err = %v, want ErrNotFound", err)
	}

	// a Nextcloud station is recorded as played too, though it has no stream of its own
	nc, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{
		Kind: store.KindStation, Type: NextcloudType, Name: "NC", URL: "http://stream.test/nc.mp3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Station(f.ctx, rd, nc.ID, true); err != nil {
		t.Fatalf("play Nextcloud station: err = %v, want nil", err)
	}
	if last, _ := f.svc.LastStreams(f.ctx, rd); len(last) != 2 || last[0].Item == nil || last[0].Item.ID != nc.ID {
		t.Errorf("last streams = %+v after a Nextcloud play, want it first and 2 in all", last)
	}
}

func TestSearchStationsNeedsName(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.SearchStations(f.ctx, f.owner, "   "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty name: err = %v, want ErrInvalid", err)
	}
}

func TestLogTextKeepsTheCause(t *testing.T) {
	cause := errors.New("connection to a local address is not allowed")
	err := fail(ErrUpstream, "podcast could not be loaded", cause)
	if got, want := LogText(err), "podcast could not be loaded: connection to a local address is not allowed"; got != want {
		t.Errorf("LogText = %q, want %q", got, want)
	}
	if got := LogText(fail(ErrUpstream, "podcast could not be loaded", nil)); got != "podcast could not be loaded" {
		t.Errorf("LogText without cause = %q", got)
	}
	if got := LogText(errors.New("plain")); got != "plain" {
		t.Errorf("LogText of plain error = %q", got)
	}
}
