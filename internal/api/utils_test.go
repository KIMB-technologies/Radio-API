package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// streamAudio is the audio the fake host serves.
const streamAudio = "AUDIO-BYTES"

// streamUUID is the Radio-Browser station the fake Radio-Browser answers for.
const streamUUID = "0123456789abcdef0123456789abcdef"

// streamHost serves the audio, the feeds and the Radio-Browser lookup of the stream tests.
func streamHost(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/station.mp3", "/ep.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			io.WriteString(w, streamAudio)
		case "/page.html": // a proxied "stream" that is a web page
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<script>fetch('/api/admin/export')</script>")
		case "/feed.xml": // one episode, enclosure /ep.mp3
			fmt.Fprintf(w, feedXML, base+"/ep.mp3", base+"/ep.mp3")
		case "/feed-final.xml": // one episode, enclosure /redirect, which leads to /ep.mp3
			fmt.Fprintf(w, feedXML, base+"/redirect", base+"/redirect")
		case "/redirect":
			http.Redirect(w, r, "/ep.mp3", http.StatusFound)
		case "/json/stations/byuuid":
			if r.URL.Query().Get("uuids") != streamUUID {
				fmt.Fprint(w, "[]")
				return
			}
			fmt.Fprintf(w, `[{"stationuuid":%q,"name":"Jazz FM","url":%q,"favicon":"","language":"jazz","country":"Germany","state":"","tags":"jazz"}]`,
				streamUUID, base+"/station.mp3")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// streamFixture is an API with a radio of alice that has a MAC and an R-ID, and a fake host with streams.
type streamFixture struct {
	*fixture
	host   *httptest.Server
	admin  string // admin token
	alice  string // alice's token
	bob    string // token of another user
	radio  store.Radio
	base   string // /api/radios/{id}/utils/stream
	nc     store.Item
	direct store.Item // station that is not proxied
	proxy  store.Item // station that is proxied
	show   store.Item // podcast that is proxied
	final  store.Item // podcast whose episodes need their final URL
	plain  store.Item // podcast that is neither proxied nor final
	broken store.Item // podcast whose feed the host does not have
}

func newStreamFixture(t *testing.T) *streamFixture {
	t.Helper()
	host := streamHost(t)
	old := browser.DefaultURL
	browser.DefaultURL = host.URL // read when the server is built, so set it first
	t.Cleanup(func() { browser.DefaultURL = old })

	f := &streamFixture{fixture: newFixture(t), host: host}
	// the feeds and the audio are on localhost, which only a server with PROXY_LOCAL_RANGE reaches
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true},
		func() time.Time { return f.now })
	f.admin = f.login(adminUser, adminPW)
	alice := f.register("alice", "alice-password")
	f.register("bob", "bob-password")
	f.alice = f.login("alice", "alice-password")
	f.bob = f.login("bob", "bob-password")

	rd := f.createRadio(f.admin, mac1, rid1, intPtr(alice.Id))
	stored, err := f.st.GetRadio(context.Background(), rd.Id)
	if err != nil {
		t.Fatal(err)
	}
	f.radio = stored
	f.base = fmt.Sprintf("/api/radios/%d/utils/stream/", rd.Id)

	ctx := context.Background()
	add := func(in store.ItemInput) store.Item {
		t.Helper()
		it, err := f.st.CreateItem(ctx, rd.Id, in)
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	f.nc = add(store.ItemInput{Kind: store.KindStation, Type: service.NextcloudType, Name: "Cloud", URL: host.URL + "/station.mp3"})
	f.direct = add(store.ItemInput{Kind: store.KindStation, Type: "radio", Name: "Direct", URL: "https://example.com/direct"})
	f.proxy = add(store.ItemInput{Kind: store.KindStation, Type: "radio", Name: "Proxy", URL: host.URL + "/station.mp3", Proxy: true})
	f.show = add(store.ItemInput{Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: host.URL + "/feed.xml", Proxy: true})
	f.final = add(store.ItemInput{Kind: store.KindPodcast, Type: "rss", Name: "Final", URL: host.URL + "/feed-final.xml", FinalURL: true})
	f.plain = add(store.ItemInput{Kind: store.KindPodcast, Type: "rss", Name: "Plain", URL: host.URL + "/feed.xml"})
	f.broken = add(store.ItemInput{Kind: store.KindPodcast, Type: "rss", Name: "Broken", URL: host.URL + "/missing.xml", Proxy: true})
	return f
}

// get sends a GET with the given token (a Bearer header when non-empty), cookie, and query.
func (f *streamFixture) get(path, token, cookie string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: tokenCookie, Value: cookie})
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// expectStatus checks the status of a stream answer.
func (f *streamFixture) expectStatus(rec *httptest.ResponseRecorder, want int, what string) {
	f.t.Helper()
	if rec.Code != want {
		f.t.Errorf("%s: status %d, want %d; body %q", what, rec.Code, want, rec.Body.String())
	}
}

// radioCount is the number of radios in the store.
func (f *streamFixture) radioCount() int {
	f.t.Helper()
	list, err := f.st.ListRadios(context.Background(), nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return len(list)
}

func TestStreamWithTokenOrCookie(t *testing.T) {
	f := newStreamFixture(t)
	station := f.base + strconv.Itoa(f.proxy.ID)
	episode := f.base + strconv.Itoa(f.show.ID) + "X1"

	for _, c := range []struct {
		name, path, token, cookie string
		want                      int
		body                      string
	}{
		{"owner, bearer, station", station, f.alice, "", http.StatusOK, streamAudio},
		{"owner, bearer, episode", episode, f.alice, "", http.StatusOK, streamAudio},
		{"owner, cookie", station, "", f.alice, http.StatusOK, streamAudio},
		{"admin may play any radio", station, f.admin, "", http.StatusOK, streamAudio},
		{"other user is refused as unknown", station, f.bob, "", http.StatusNotFound, ""},
		{"no identity and no token", station, "", "", http.StatusUnauthorized, ""},
		{"unknown token", station, "not-a-token", "", http.StatusUnauthorized, ""},
	} {
		rec := f.get(c.path, c.token, c.cookie)
		f.expectStatus(rec, c.want, c.name)
		if c.body != "" && rec.Body.String() != c.body {
			t.Errorf("%s: body %q, want %q", c.name, rec.Body.String(), c.body)
		}
	}
}

func TestStreamWithRadioToken(t *testing.T) {
	f := newStreamFixture(t)
	ctx := context.Background()
	station := f.base + strconv.Itoa(f.proxy.ID)
	token := f.radio.RadioToken

	// the radio_token of the radio, as the Radio-API puts it into its stream links
	rec := f.get(station+"?radio_token="+token, "", "")
	f.expectStatus(rec, http.StatusOK, "radio_token")
	if rec.Body.String() != streamAudio {
		t.Errorf("radio_token: body %q, want the audio", rec.Body.String())
	}
	f.expectStatus(f.get(f.base+strconv.Itoa(f.show.ID)+"X1?radio_token="+token, "", ""), http.StatusOK, "radio_token, episode")

	// an XML radio adds its mac to its requests, a JSON radio its rid: both are ignored next to the token
	f.expectStatus(f.get(station+"?radio_token="+token+"&mac="+mac1, "", ""), http.StatusOK, "radio_token with mac")
	f.expectStatus(f.get(station+"?radio_token="+token+"&rid="+rid1, "", ""), http.StatusOK, "radio_token with rid")

	// the identities alone are no way in: the streams take the radio_token or a token of the owner
	f.expectStatus(f.get(station+"?mac="+mac1, "", ""), http.StatusUnauthorized, "mac alone")
	f.expectStatus(f.get(station+"?rid="+rid1, "", ""), http.StatusUnauthorized, "rid alone")

	// an unknown or malformed token is refused, and no radio is created for it
	before := f.radioCount()
	for _, path := range []string{
		station + "?radio_token=" + strings.Repeat("A", 26),
		station + "?radio_token=short",
		station + "?radio_token=",
	} {
		f.expectStatus(f.get(path, "", ""), http.StatusUnauthorized, path)
	}
	if after := f.radioCount(); after != before {
		t.Errorf("radios: %d before, %d after unknown tokens; want no new radio", before, after)
	}

	// the token must belong to the radio of the path
	other := f.createRadio(f.admin, mac2, rid2, nil)
	otherStored, err := f.st.GetRadio(ctx, other.Id)
	if err != nil {
		t.Fatal(err)
	}
	f.expectStatus(f.get(station+"?radio_token="+otherStored.RadioToken, "", ""), http.StatusNotFound, "token of another radio")
	f.expectStatus(f.get(fmt.Sprintf("/api/radios/%d/utils/stream/%d?radio_token=%s", other.Id, f.proxy.ID, token), "", ""),
		http.StatusNotFound, "token of another radio, other path")

	// with a radio_token no other token is read
	f.expectStatus(f.get(station+"?radio_token="+token, "not-a-token", ""), http.StatusOK, "radio_token beats an invalid bearer")

	// unclaiming renews the token: the old one stops working, the new one works
	if err := f.st.UnclaimRadio(ctx, f.radio.ID); err != nil {
		t.Fatal(err)
	}
	f.expectStatus(f.get(station+"?radio_token="+token, "", ""), http.StatusUnauthorized, "old token after unclaim")
	renewed, err := f.st.GetRadio(ctx, f.radio.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.expectStatus(f.get(station+"?radio_token="+renewed.RadioToken, "", ""), http.StatusOK, "new token after unclaim")
}

func TestStreamRedirectsAndStatusCodes(t *testing.T) {
	f := newStreamFixture(t)
	ident := "?radio_token=" + f.radio.RadioToken
	cases := []struct {
		name, path string
		want       int
		location   string // for a redirect
	}{
		{"station not proxied", f.base + strconv.Itoa(f.direct.ID) + ident, http.StatusFound, "https://example.com/direct"},
		{"episode of a plain podcast", f.base + strconv.Itoa(f.plain.ID) + "X1" + ident, http.StatusFound, f.host.URL + "/ep.mp3"},
		{"episode of a final-URL podcast follows its redirects", f.base + strconv.Itoa(f.final.ID) + "X1" + ident, http.StatusFound, f.host.URL + "/ep.mp3"},
		{"Radio-Browser station", f.base + streamUUID + ident, http.StatusFound, f.host.URL + "/station.mp3"},
		{"Radio-Browser station, unknown", f.base + "fedcba98765432100123456789abcdef" + ident, http.StatusNotFound, ""},
		{"Nextcloud station, redirected to its route", f.base + strconv.Itoa(f.nc.ID) + ident, http.StatusFound, ""},
		{"unknown station", f.base + "999999" + ident, http.StatusNotFound, ""},
		{"unknown episode", f.base + strconv.Itoa(f.show.ID) + "X7" + ident, http.StatusNotFound, ""},
		{"podcast as a station", f.base + strconv.Itoa(f.show.ID) + ident, http.StatusBadRequest, ""},
		{"station as an episode", f.base + strconv.Itoa(f.proxy.ID) + "X1" + ident, http.StatusBadRequest, ""},
		{"not an ID", f.base + "abc" + ident, http.StatusBadRequest, ""},
		{"episode without a number", f.base + strconv.Itoa(f.show.ID) + "X" + ident, http.StatusBadRequest, ""},
		{"proxied podcast whose feed is missing", f.base + strconv.Itoa(f.broken.ID) + "X1" + ident, http.StatusBadGateway, ""},
	}
	for _, c := range cases {
		rec := f.get(c.path, "", "")
		f.expectStatus(rec, c.want, c.name)
		if c.location != "" && rec.Header().Get("Location") != c.location {
			t.Errorf("%s: Location %q, want %q", c.name, rec.Header().Get("Location"), c.location)
		}
		if c.want >= 400 && !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s: error content type %q, want JSON", c.name, rec.Header().Get("Content-Type"))
		}
	}
}

// Fetching a stream changes nothing: no Recent entry, and no station counted as played.
func TestStreamHasNoSideEffects(t *testing.T) {
	f := newStreamFixture(t)
	ctx := context.Background()
	ident := "?radio_token=" + f.radio.RadioToken
	// the proxied station and episode stream (200), the others redirect
	f.expectStatus(f.get(f.base+strconv.Itoa(f.proxy.ID)+ident, "", ""), http.StatusOK, "proxied station")
	f.expectStatus(f.get(f.base+strconv.Itoa(f.show.ID)+"X1"+ident, "", ""), http.StatusOK, "proxied episode")
	for _, path := range []string{
		f.base + strconv.Itoa(f.direct.ID) + ident,
		f.base + streamUUID + ident,
	} {
		f.expectStatus(f.get(path, "", ""), http.StatusFound, path)
	}

	recent, err := f.st.ListLastStreams(ctx, f.radio.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 0 {
		t.Errorf("Recent has %d entries after fetching streams; want none", len(recent))
	}
}

// The views carry the stream route with no identity: the logged in client plays it with its cookie, and
// the radio's own API adds its identity to the links it gives.
func TestViewsLinkTheStreamRoute(t *testing.T) {
	f := newStreamFixture(t)
	base := fmt.Sprintf("/api/radios/%d/radio", f.radio.ID)

	st := expectJSON[RadioStation](f.fixture, f.do("GET", base+"/station/"+strconv.Itoa(f.proxy.ID), f.alice, nil), http.StatusOK)
	if st.Stream != f.base+strconv.Itoa(f.proxy.ID) {
		t.Errorf("proxied station stream = %q", st.Stream)
	}
	st = expectJSON[RadioStation](f.fixture, f.do("GET", base+"/station/"+strconv.Itoa(f.direct.ID), f.alice, nil), http.StatusOK)
	if st.Stream != "https://example.com/direct" {
		t.Errorf("station not proxied: stream = %q, want its URL", st.Stream)
	}
	ep := expectJSON[RadioEpisode](f.fixture, f.do("GET", base+"/episodes/"+strconv.Itoa(f.show.ID)+"X1", f.alice, nil), http.StatusOK)
	if ep.Stream != f.base+strconv.Itoa(f.show.ID)+"X1" {
		t.Errorf("proxied episode stream = %q", ep.Stream)
	}

	// the played stream of the view works with the cookie alone, as the web UI plays it
	f.expectStatus(f.get(f.base+strconv.Itoa(f.proxy.ID), "", f.alice), http.StatusOK, "cookie plays the view's stream")
}

// A proxied station whose host answers a web page is not passed on: the page would run on this server's
// origin, where the login cookie of the Web UI is sent (an admin who opens the link would run its script).
func TestStreamRefusesProxiedPage(t *testing.T) {
	f := newStreamFixture(t)
	page, err := f.st.CreateItem(context.Background(), f.radio.ID, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Page", URL: f.host.URL + "/page.html", Proxy: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := f.get(f.base+strconv.Itoa(page.ID)+"?radio_token="+f.radio.RadioToken, "", "")
	f.expectStatus(rec, http.StatusBadGateway, "proxied web page")
	if strings.Contains(rec.Body.String(), "script") || strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("the page was passed on: %q %q", rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("answer without nosniff: %v", rec.Header())
	}

	// the audio of a proxied station keeps its type, with nosniff and the sandbox policy
	rec = f.get(f.base+strconv.Itoa(f.proxy.ID)+"?radio_token="+f.radio.RadioToken, "", "")
	f.expectStatus(rec, http.StatusOK, "proxied audio")
	if h := rec.Header(); h.Get("Content-Type") != "audio/mpeg" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") == "" {
		t.Errorf("proxied audio headers: %v", h)
	}
}

// A radio plays three proxied streams at once. The fourth stops the oldest, also when the client of that one
// does not read any more, as after a lost connection. Its client sees that the stream was cut.
func TestStreamLimitStopsTheOldest(t *testing.T) {
	// the server is stopped while it writes, or while it waits because the client got enough for now
	t.Run("client does not read", func(t *testing.T) { testStreamLimit(t, false) })
	t.Run("client reads", func(t *testing.T) { testStreamLimit(t, true) })
}

func testStreamLimit(t *testing.T, reads bool) {
	f := newStreamFixture(t)
	upstreamDone := make(chan struct{}, 4)
	live := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { upstreamDone <- struct{}{} }()
		w.Header().Set("Content-Type", "audio/mpeg")
		for buf := make([]byte, 32<<10); ; {
			if _, err := w.Write(buf); err != nil {
				return
			}
		}
	}))
	defer live.Close()
	st, err := f.st.CreateItem(context.Background(), f.radio.ID, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Live", URL: live.URL, Proxy: true})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(f.h)
	defer srv.Close()

	var bodies []io.ReadCloser
	defer func() {
		for _, b := range bodies {
			b.Close()
		}
	}()
	play := func() {
		t.Helper()
		resp, err := http.Get(srv.URL + f.base + strconv.Itoa(st.ID) + "?radio_token=" + f.radio.RadioToken)
		if err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
	}
	for range 3 {
		play()
	}
	ended := make(chan error, 1) // how the oldest stream ends for its client
	oldest := bodies[0]          // play changes bodies while this one is read
	readOldest := func() {
		_, err := io.Copy(io.Discard, oldest)
		ended <- err
	}
	if reads {
		go readOldest()
	}
	select {
	case <-upstreamDone:
		t.Fatal("a stream was stopped below the limit")
	case <-time.After(200 * time.Millisecond):
	}
	play()
	select {
	case <-upstreamDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the oldest stream was not stopped")
	}
	if !reads {
		go readOldest()
	}
	if err := <-ended; err == nil {
		t.Error("the stopped stream ended like a complete one")
	}
	if _, err := io.ReadFull(bodies[3], make([]byte, 1<<10)); err != nil {
		t.Errorf("the new stream does not play: %v", err)
	}
}

// lateDeadline is a ResponseWriter that takes a moment to set its deadline.
type lateDeadline struct {
	http.ResponseWriter
	set atomic.Bool
}

func (w *lateDeadline) SetWriteDeadline(time.Time) error {
	time.Sleep(20 * time.Millisecond)
	w.set.Store(true)
	return nil
}

// The deadline of a stopped stream is set before its handler returns. Later, the end of the answer may be sent
// already, and with HTTP/2 the writer is gone, so that using it ends the app.
func TestStoppedStreamHasItsDeadline(t *testing.T) {
	s := &Server{svc: service.New(service.Options{})}
	for _, stopped := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		w := &lateDeadline{ResponseWriter: httptest.NewRecorder()}
		_, done := s.startStream(w, httptest.NewRequestWithContext(ctx, "GET", "/", nil), store.Radio{ID: 1})
		if stopped {
			cancel()
		}
		done()
		cancel()
		if w.set.Load() != stopped {
			t.Errorf("stopped = %v: deadline set = %v when the handler returns", stopped, !stopped)
		}
	}
}
