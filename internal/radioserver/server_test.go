package radioserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/jsonapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/xmlapi"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

const (
	testMAC = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testRID = "NAJJG59PI2T0K1L7L5Y8"
	// the audio the fake station serves
	audio = "AUDIO-BYTES"
)

// feedXML is a podcast feed with one episode whose audio is served by the fake host.
const feedXML = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>My Show</title>
<item><title>First</title><enclosure url="%s/ep.mp3" type="audio/mpeg"/></item>
</channel></rss>`

// feedTwoXML is a podcast feed with two episodes; the two %s are the host address.
const feedTwoXML = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Two Show</title>
<item><title>Episode A</title><enclosure url="%s/a.mp3" type="audio/mpeg"/></item>
<item><title>Episode B</title><enclosure url="%s/b.mp3" type="audio/mpeg"/></item>
</channel></rss>`

// radioBrowserFake answers the Radio-Browser paths the legacy pages use: two stations, and small lists of
// countries, states, tags and languages.
func radioBrowserFake(w http.ResponseWriter, r *http.Request) {
	jazz := map[string]any{"stationuuid": "01234567-89ab-cdef-0123-456789abcdef", "name": "Jazz FM",
		"url": "https://example.com/jazz.mp3", "favicon": "", "language": "jazz", "country": "Germany",
		"state": "Berlin", "tags": "jazz,swing"}
	news := map[string]any{"stationuuid": "fedcba98-7654-3210-fedc-ba9876543210", "name": "News 24",
		"url": "https://example.com/news.mp3", "favicon": "", "language": "german", "country": "Germany",
		"state": "Hamburg", "tags": "news"}
	if strings.Contains(r.URL.Path, "broken") || strings.Contains(r.URL.Path, "Broken") {
		http.Error(w, "down", http.StatusInternalServerError)
		return
	}
	var out any
	switch {
	case r.URL.Path == "/json/countries":
		out = []map[string]any{{"name": "Germany", "iso_3166_1": "DE"}, {"name": "France", "iso_3166_1": "FR"}}
	case strings.HasPrefix(r.URL.Path, "/json/states/"):
		out = []map[string]any{{"name": "Berlin"}, {"name": "Hamburg"}}
	case r.URL.Path == "/json/tags" || r.URL.Path == "/json/languages":
		out = []map[string]any{{"name": "jazz"}, {"name": "news"}}
	case strings.HasPrefix(r.URL.Path, "/json/url/"):
		out = map[string]any{"ok": true}
	case r.URL.Path == "/json/stations/byuuid":
		list := []map[string]any{}
		for _, st := range []map[string]any{jazz, news} {
			if st["stationuuid"] == r.URL.Query().Get("uuids") {
				list = append(list, st)
			}
		}
		out = list
	default:
		out = []map[string]any{jazz, news}
	}
	_ = json.NewEncoder(w).Encode(out)
}

// fixture is the radio route on a temporary store, with a fake host for audio and feeds.
type fixture struct {
	t     *testing.T
	st    *store.Store
	h     http.Handler
	host  *httptest.Server
	radio store.Radio // registered by MAC
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t}
	f.host = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/json/") {
			radioBrowserFake(w, r)
			return
		}
		switch r.URL.Path {
		case "/feed.xml":
			fmt.Fprintf(w, feedXML, "http://"+r.Host)
		case "/feed2.xml":
			fmt.Fprintf(w, feedTwoXML, "http://"+r.Host, "http://"+r.Host)
		case "/station.mp3", "/ep.mp3", "/a.mp3", "/b.mp3":
			io.WriteString(w, audio)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.host.Close)

	oldURL := browser.DefaultURL
	browser.DefaultURL = f.host.URL
	t.Cleanup(func() { browser.DefaultURL = oldURL })

	st, err := store.Open(filepath.Join(t.TempDir(), "radio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f.st = st

	client := outbound.NewClient(true) // the fake host is on localhost
	now := func() time.Time { return time.Unix(1_700_000_000, 0) }
	svc := service.New(service.Options{
		Store:       st,
		Podcasts:    podcast.NewLoader(client, time.Minute),
		Browser:     browser.New(client),
		Tracker:     service.NewTracker(st, now),
		CacheExpire: time.Minute,
		Now:         now,
	})
	texts, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	core := radioapi.New(radioapi.Options{Service: svc, Bundle: texts})
	f.h = New(Options{
		Service: svc,
		XML:     xmlapi.NewHandler(core),
		JSON:    jsonapi.NewHandler(core),
	})

	mac := testMAC
	f.radio, err = st.RegisterRadio(context.Background(), &mac, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// do sends a GET request to the route and returns the response.
func (f *fixture) do(path string, header map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://radio.example"+path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// jsonAuth is the Authorization header of a JSON radio with the R-ID rid.
func jsonAuth(rid string) map[string]string {
	return map[string]string{"Authorization": base64.StdEncoding.EncodeToString([]byte(rid + ":secret"))}
}

func TestLoginStubAnswersOldRadios(t *testing.T) {
	f := newFixture(t)
	rec := f.do("/setupapp/hama/asp/BrowseXML/loginXML.asp?token=0", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<EncryptedToken>") {
		t.Fatalf("login = %d %q, want the encrypted token", rec.Code, rec.Body.String())
	}
}

func TestXMLRadioIdentifiedByMAC(t *testing.T) {
	f := newFixture(t)
	rec := f.do("/xml?mac="+testMAC, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<") || strings.HasPrefix(rec.Body.String(), "{") {
		t.Fatalf("body = %q, want the XML protocol", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "GUI-Code: "+f.radio.Code) {
		t.Errorf("start page does not show the GUI code %s", f.radio.Code)
	}
}

func TestJSONRadioIdentifiedByRID(t *testing.T) {
	f := newFixture(t)
	rec := f.do("/", jsonAuth(testRID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.HasPrefix(strings.TrimSpace(rec.Body.String()), "{") {
		t.Fatalf("body = %q, want the JSON protocol", rec.Body.String())
	}
	// the new radio is registered by its RID, and has no MAC
	rd, err := f.st.RadioByRID(context.Background(), testRID)
	if err != nil || rd.MAC != nil {
		t.Fatalf("radio by RID = %+v, %v; want a registered radio without MAC", rd, err)
	}
}

func TestUnknownRadioIsSentToWebUI(t *testing.T) {
	f := newFixture(t)
	rec := f.do("/", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/app/" {
		t.Fatalf("no radio: %d %q, want 303 to /app/", rec.Code, rec.Header().Get("Location"))
	}
	// yesStay is gone: it does not change the answer
	if rec := f.do("/?yesStay", nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/app/" {
		t.Fatalf("yesStay: %d %q, want 303 to /app/", rec.Code, rec.Header().Get("Location"))
	}
	// streams are not served here any more: the old stream path is an unknown request without identity
	if rec := f.do("/stream.php?id=1000", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("old stream path without radio: %d, want 303 to the web UI", rec.Code)
	}
}

func TestOtherPathsAnswerTheStartPage(t *testing.T) {
	f := newFixture(t)
	start := f.do("/xml?mac="+testMAC, nil).Body.String()
	other := f.do("/xml/nothing-here?mac="+testMAC, nil).Body.String()
	if start != other {
		t.Fatalf("unknown path differs from the start page:\n%s\n---\n%s", start, other)
	}
}

// /xml/recent and /frontiersmart/recent are routes of their own, not the start page: an empty radio says it has
// no recent streams.
func TestRecentIsARoute(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct {
		path   string
		header map[string]string
	}{
		{"/xml/recent?mac=" + testMAC, nil},
		{"/frontiersmart/recent", jsonAuth(testRID)},
	} {
		rec := f.do(c.path, c.header)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "You do not have recent streams.") {
			t.Errorf("%s: status %d, body %q; want the empty recent page", c.path, rec.Code, rec.Body.String())
		}
	}
	// the message is translated, as the other texts of the radio
	rec := f.do("/xml/recent?dlang=ger&mac="+testMAC, nil)
	if !strings.Contains(rec.Body.String(), "Sie haben noch nichts gehört!") {
		t.Errorf("German empty recent page: %q", rec.Body.String())
	}
}

// A zero-padded episode ID is the same episode as its canonical form: 00<podcast>X01 plays the stream of
// <podcast>X1, and the stream link names it canonically.
func TestZeroPaddedEpisodeIsTheCanonicalEpisode(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	show, err := f.st.CreateItem(ctx, f.radio.ID, store.ItemInput{
		Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: f.host.URL + "/feed.xml", Proxy: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	padded := fmt.Sprintf("00%dX01", show.ID)
	rec := f.do("/xml/Search.asp?mac="+testMAC+"&sSearchtype=5&Search="+padded, nil)
	want := fmt.Sprintf("/api/radios/%d/utils/stream/%dX1?radio_token=%s", f.radio.ID, show.ID, f.radio.RadioToken)
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("padded episode: body does not contain %q:\n%s", want, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), padded) {
		t.Errorf("padded episode: the answer names the padded ID %q:\n%s", padded, rec.Body.String())
	}
}
