package radioapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/ownstreams"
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

// entryNames returns the names of the entries of a page.
func entryNames(p Page) []string {
	var names []string
	for _, e := range p.Entries {
		names = append(names, e.Name)
	}
	return names
}

// newStreamsCore is a Core whose own streams are the given list (STREAM_JSON).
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
