package radioserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/access"
	"kimb-technologies.eu/radio-api/internal/api"
	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/emulator"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/outbound"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/jsonapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/xmlapi"
	"kimb-technologies.eu/radio-api/internal/server"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// The emulator tests run the emulator, the radio of the test suite, against the Radio-API as a whole: the
// radio routes and the JSON API (which has the utility routes of the streams and logos), on a store of
// their own. Their content is served by a host of the test too, so no request leaves the machine.

// emulatorHost serves the audio and the feed of the content, and the Radio-Browser answers with stations
// whose streams are on this host.
func emulatorHost(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/json/"):
			writeEmulatorBrowser(w, r)
		case r.URL.Path == "/feed2.xml":
			io.WriteString(w, emulatorFeed(r.Host))
		case r.URL.Path == "/station.mp3", r.URL.Path == "/a.mp3", r.URL.Path == "/b.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			io.WriteString(w, audio)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// emulatorFeed is a podcast with two episodes, whose audio is on the host that serves the feed.
func emulatorFeed(host string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Show</title>
<item><title>Episode A</title><enclosure url="http://` + host + `/a.mp3" type="audio/mpeg"/></item>
<item><title>Episode B</title><enclosure url="http://` + host + `/b.mp3" type="audio/mpeg"/></item>
</channel></rss>`
}

// writeEmulatorBrowser answers the Radio-Browser paths the walk uses: the countries, the states and the
// tags as short lists, and any station list as two stations on this host.
func writeEmulatorBrowser(w http.ResponseWriter, r *http.Request) {
	base := "http://" + r.Host
	station := func(uuid, name string) map[string]any {
		return map[string]any{"stationuuid": uuid, "name": name, "url": base + "/station.mp3", "favicon": "",
			"language": "jazz", "country": "Germany", "state": "Berlin", "tags": "jazz"}
	}
	var out any
	switch {
	case r.URL.Path == "/json/countries":
		out = []map[string]any{{"name": "Germany", "iso_3166_1": "DE"}}
	case strings.HasPrefix(r.URL.Path, "/json/states/"):
		out = []map[string]any{{"name": "Berlin"}}
	case r.URL.Path == "/json/tags" || r.URL.Path == "/json/languages":
		out = []map[string]any{{"name": "jazz"}}
	case r.URL.Path == "/json/stations/byuuid":
		out = []map[string]any{station("01234567-89ab-cdef-0123-456789abcdef", "Jazz FM")}
	default:
		out = []map[string]any{station("01234567-89ab-cdef-0123-456789abcdef", "Jazz FM"),
			station("fedcba98-7654-3210-fedc-ba9876543210", "News 24")}
	}
	_ = json.NewEncoder(w).Encode(out)
}

// newEmulatorHandler is the Radio-API as the server runs it: the JSON API on /api/ and the radio routes on
// the rest. The Radio-Browser calls go to host.
func newEmulatorHandler(t *testing.T, host *httptest.Server) (http.Handler, *store.Store) {
	t.Helper()
	oldURL := browser.DefaultURL
	browser.DefaultURL = host.URL
	t.Cleanup(func() { browser.DefaultURL = oldURL })

	st, err := store.Open(filepath.Join(t.TempDir(), "radio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	client := outbound.NewClient(true) // the host is on localhost
	now := func() time.Time { return time.Unix(1_700_000_000, 0) }
	svc := service.New(service.Options{
		Store:       st,
		Podcasts:    podcast.NewLoader(client, time.Minute),
		Browser:     browser.New(client),
		Tracker:     playback.NewTracker(st, now),
		CacheExpire: time.Minute,
		Now:         now,
	})
	texts, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	core := radioapi.New(radioapi.Options{Service: svc, Bundle: texts})
	radio := New(Options{Service: svc, XML: xmlapi.NewHandler(core), JSON: jsonapi.NewHandler(core)})
	jsonAPI := api.New(st, svc, api.Options{TokenExpire: time.Hour, Client: client, Texts: texts})
	// the same mux as the app (server.New), so /logo-default.png and the utility routes are answered as in
	// production; the Web UI is not used by the emulator
	filter, err := access.New("all", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return server.New(filter, log.New(io.Discard, "", 0), false, jsonAPI, http.NotFoundHandler(), radio), st
}

// emulatorContent gives a radio the content of the emulator tests: a favorite category, two stations, a
// podcast and a proxied copy of it.
func emulatorContent(t *testing.T, st *store.Store, rd store.Radio, host string) {
	t.Helper()
	ctx := context.Background()
	cat, err := st.CreateCategory(ctx, rd.ID, "Jazz", true)
	if err != nil {
		t.Fatal(err)
	}
	items := []store.ItemInput{
		{Kind: store.KindStation, Name: "Jazz Item", Type: "radio", URL: host + "/station.mp3", CategoryID: &cat.ID},
		{Kind: store.KindStation, Name: "Radio One", Type: "radio", URL: host + "/station.mp3"},
		{Kind: store.KindPodcast, Name: "Show", Type: "rss", URL: host + "/feed2.xml"},
		{Kind: store.KindPodcast, Name: "Proxied", Type: "rss", URL: host + "/feed2.xml", Proxy: true},
	}
	for _, in := range items {
		if _, err := st.CreateItem(ctx, rd.ID, in); err != nil {
			t.Fatal(err)
		}
	}
}

// emulatorServers serves the Radio-API over plain HTTP for an XML radio (its MAC) and over HTTPS for a JSON
// radio (its R-ID). Each radio holds the emulator's content.
func emulatorServers(t *testing.T) (xmlURL, jsonURL string) {
	t.Helper()
	host := emulatorHost(t)
	h, st := newEmulatorHandler(t, host)

	mac := testMAC
	xmlRadio, err := st.RegisterRadio(context.Background(), &mac, nil)
	if err != nil {
		t.Fatal(err)
	}
	rid := testRID
	jsonRadio, err := st.RegisterRadio(context.Background(), nil, &rid)
	if err != nil {
		t.Fatal(err)
	}
	emulatorContent(t, st, xmlRadio, host.URL)
	emulatorContent(t, st, jsonRadio, host.URL)

	xmlSrv := httptest.NewServer(h)
	t.Cleanup(xmlSrv.Close)
	jsonSrv := httptest.NewTLSServer(h)
	t.Cleanup(jsonSrv.Close)
	return xmlSrv.URL, jsonSrv.URL
}

// emulatorSession is the emulator against the server at url, with the identity of the test radios.
func emulatorSession(t *testing.T, url string) *emulator.Session {
	t.Helper()
	tg, err := emulator.ParseTarget(url, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := emulator.NewSession(tg, emulator.Identity{MAC: testMAC, RID: testRID}, "en")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestEmulatorWalkPasses: the default script of the emulator (the walk) finds no error on either radio.
func TestEmulatorWalkPasses(t *testing.T) {
	xmlURL, jsonURL := emulatorServers(t)
	for name, url := range map[string]string{"xml": xmlURL, "json": jsonURL} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			failed, err := emulator.RunText(context.Background(), emulatorSession(t, url), emulator.DefaultScript(), &out, false)
			if err != nil {
				t.Fatal(err)
			}
			t.Log(out.String()) // the steps, with -v
			if failed != 0 {
				t.Errorf("%d failed check(s):\n%s", failed, out.String())
			}
		})
	}
}

// TestEmulatorScripts runs each script of testdata/emulator against the radio its name names: xml-*.emu
// against the XML radio, json-*.emu against the JSON radio. Every check of a script must hold.
func TestEmulatorScripts(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "emulator", "*.emu"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no scripts in testdata/emulator")
	}
	xmlURL, jsonURL := emulatorServers(t)
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			name := filepath.Base(file)
			var url string
			switch {
			case strings.HasPrefix(name, "xml-"):
				url = xmlURL
			case strings.HasPrefix(name, "json-"):
				url = jsonURL
			default:
				t.Fatal("name the script xml-... or json-..., so that it knows its radio")
			}
			var out bytes.Buffer
			failed, err := emulator.RunText(context.Background(), emulatorSession(t, url), string(src), &out, false)
			if err != nil {
				t.Fatal(err)
			}
			t.Log(out.String())
			if failed != 0 {
				t.Errorf("%d failed check(s):\n%s", failed, out.String())
			}
		})
	}
}
