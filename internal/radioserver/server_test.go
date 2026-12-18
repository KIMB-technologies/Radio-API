package radioserver

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/outbound"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/jsonapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/xmlapi"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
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
		switch r.URL.Path {
		case "/feed.xml":
			fmt.Fprintf(w, feedXML, "http://"+r.Host)
		case "/station.mp3", "/ep.mp3":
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
		Client:      client,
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
	f.h = New(Options{
		Service: svc,
		XML:     xmlapi.NewHandler(core),
		JSON:    jsonapi.NewHandler(core),
		Client:  client,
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
	rec := f.do("/?mac="+testMAC, nil)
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
	rec = f.do("/?yesStay", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Unauthorized") {
		t.Fatalf("yesStay: %d %q, want the plain text answer", rec.Code, rec.Body.String())
	}
	if rec := f.do("/stream.php?id=1000", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("stream without radio: %d, want 401", rec.Code)
	}
}

func TestOtherPathsAnswerTheStartPage(t *testing.T) {
	f := newFixture(t)
	start := f.do("/?mac="+testMAC, nil).Body.String()
	other := f.do("/index?mac="+testMAC, nil).Body.String()
	if start != other {
		t.Fatalf("unknown path differs from the start page:\n%s\n---\n%s", start, other)
	}
}

// /recent is a route of its own, not the start page: an empty radio says it has no recent streams.
func TestRecentIsARoute(t *testing.T) {
	f := newFixture(t)
	for _, path := range []string{"/recent?mac=" + testMAC, "/recent?rid=" + testRID} {
		rec := f.do(path, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "You do not have recent streams.") {
			t.Errorf("%s: status %d, body %q; want the empty recent page", path, rec.Code, rec.Body.String())
		}
	}
}

func TestStreamProxiesStationAndEpisode(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	station, err := f.st.CreateItem(ctx, f.radio.ID, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Radio", URL: f.host.URL + "/station.mp3", Proxy: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	show, err := f.st.CreateItem(ctx, f.radio.ID, store.ItemInput{
		Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: f.host.URL + "/feed.xml",
	})
	if err != nil {
		t.Fatal(err)
	}

	rec := f.do("/stream.php?id="+strconv.Itoa(station.ID)+"&mac="+testMAC, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != audio {
		t.Errorf("station stream = %d %q, want the audio", rec.Code, rec.Body.String())
	}
	rec = f.do("/stream.php?id="+strconv.Itoa(show.ID)+"&eid=1&mac="+testMAC, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != audio {
		t.Errorf("episode stream = %d %q, want the audio", rec.Code, rec.Body.String())
	}

	if rec := f.do("/stream.php?id=999999&mac="+testMAC, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown station: %d, want 404", rec.Code)
	}
	if rec := f.do("/stream.php?id=abc&mac="+testMAC, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid id: %d, want 400", rec.Code)
	}
	if rec := f.do("/stream.php?id="+strconv.Itoa(show.ID)+"&mac="+testMAC, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("podcast without episode: %d, want 400", rec.Code)
	}
	if rec := f.do("/stream.php?id="+strconv.Itoa(show.ID)+"&eid=7&mac="+testMAC, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown episode: %d, want 404", rec.Code)
	}
}

// A JSON radio sends no Authorization header to audio streams: its stream links carry rid instead.
func TestJSONRadioStreamsWithRIDParameter(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rid := "NAJJG59PI2T0K1L7L5Y8"
	rd, err := f.st.RegisterRadio(ctx, nil, &rid)
	if err != nil {
		t.Fatal(err)
	}
	station, err := f.st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Radio", URL: f.host.URL + "/station.mp3", Proxy: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	rec := f.do("/stream.php?id="+strconv.Itoa(station.ID)+"&rid="+rid, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != audio {
		t.Fatalf("stream with rid: status %d, body %d bytes; want the proxied audio", rec.Code, rec.Body.Len())
	}
	if rec := f.do("/stream.php?id="+strconv.Itoa(station.ID), nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("stream without identity: status %d, want 401", rec.Code)
	}
}
