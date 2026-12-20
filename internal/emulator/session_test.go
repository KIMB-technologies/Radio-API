package emulator

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

var testID = Identity{MAC: "c0d414e16b8a0789796e088387337fab", RID: "NAJJG59PI2T0K1L7L5Y8"}

// session returns a session against srv, the way the command builds it for an IP address.
func session(t *testing.T, arg string) *Session {
	t.Helper()
	tg, err := ParseTarget(arg, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSession(tg, testID, "en")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// errorsOf returns the error findings of the findings.
func errorsOf(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		if f.Level == LevelError {
			out = append(out, f.Text)
		}
	}
	return out
}

func TestWalkThroughFakeRadio(t *testing.T) {
	fr, srv := newFakeServer(t, faults{})
	s := session(t, srv.URL) // 127.0.0.1: the radio names go to this address

	start := s.Start(context.Background())
	if errs := errorsOf(start.Findings); len(errs) > 0 {
		t.Fatalf("start page errors: %v", errs)
	}
	if len(start.Items) != 2 || start.Items[0].Type != "Dir" || start.Items[0].Title() != "Radio" {
		t.Fatalf("start items: %+v", start.Items)
	}

	dir, err := s.Open(context.Background(), start, 0)
	if err != nil {
		t.Fatal(err)
	}
	if errs := errorsOf(dir.Findings); len(errs) > 0 {
		t.Fatalf("directory errors: %v", errs)
	}
	if dir.Previous == "" {
		t.Fatal("directory has no Previous URL")
	}

	play, err := s.Open(context.Background(), dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	if errs := errorsOf(play.Findings); len(errs) > 0 {
		t.Fatalf("station errors: %v", errs)
	}
	if play.Detail == nil || play.Detail.Stream == nil || play.Detail.Stream.ContentType != "audio/mpeg" {
		t.Fatalf("station detail: %+v", play.Detail)
	}
	if play.Detail.Stream.Method != http.MethodHead {
		t.Errorf("stream checked with %s, want HEAD", play.Detail.Stream.Method)
	}
	if play.Detail.Logo == nil || play.Detail.Logo.ContentType != "image/png" {
		t.Errorf("logo: %+v", play.Detail.Logo)
	}

	// the radio asks the start page with its parameters, the search with them, and the stream without
	if got := fr.seen("/setupapp/hama/asp/BrowseXML/loginXML.asp?token=0"); len(got) != 1 || got[0].URL.Query().Has("mac") {
		t.Errorf("login check must have no parameters: %v", got)
	}
	search := fr.seen("/Search.asp?")
	if len(search) != 1 || search[0].URL.Query().Get("mac") != testID.MAC || search[0].URL.Query().Get("dlang") != "eng" ||
		search[0].URL.Query().Get("ven") != "hama7" || search[0].URL.Query().Get("fver") != "8" {
		t.Errorf("search request parameters: %v", search)
	}
	for _, r := range fr.seen("/stream/") {
		if r.URL.Query().Has("mac") {
			t.Errorf("stream request leaks the MAC: %s", r.URL)
		}
	}
	// the Host header is the radio's name, for every request
	for _, r := range fr.requests {
		if r.Host != XMLHost {
			t.Errorf("request sent with Host %q: %s", r.Host, r.URL)
		}
	}
}

func TestBackGoesToPrevious(t *testing.T) {
	_, srv := newFakeServer(t, faults{})
	s := session(t, srv.URL)
	start := s.Start(context.Background())
	dir, _ := s.Open(context.Background(), start, 0)
	back, err := s.Back(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Items) != 2 || back.Items[0].Title() != "Radio" {
		t.Fatalf("back did not reach the start page: %+v", back.Items)
	}
}

func TestHeadRefusedFallsBackToGet(t *testing.T) {
	_, srv := newFakeServer(t, faults{})
	s := session(t, srv.URL)
	start := s.Start(context.Background())
	dir, _ := s.Open(context.Background(), start, 0)
	play, err := s.Open(context.Background(), dir, 2) // station 1001, whose stream refuses HEAD
	if err != nil {
		t.Fatal(err)
	}
	st := play.Detail.Stream
	if st == nil || st.Method != http.MethodGet || len(st.Exchanges) != 2 {
		t.Fatalf("stream check: %+v", st)
	}
	if !strings.Contains(st.Exchanges[1].Note, "HEAD refused (405)") {
		t.Errorf("note %q", st.Exchanges[1].Note)
	}
	if len(errorsOf(st.Findings)) > 0 {
		t.Errorf("GET fallback reported errors: %v", errorsOf(st.Findings))
	}
}

// A failing stream is reported once, in the stream's own findings, not again in the view.
func TestFailingStreamIsReportedOnce(t *testing.T) {
	_, srv := newFakeServer(t, faults{})
	s := session(t, srv.URL)
	start := s.Start(context.Background())
	dir, _ := s.Open(context.Background(), start, 0)
	play, err := s.Open(context.Background(), dir, 3) // station 1002, whose stream answers 502
	if err != nil {
		t.Fatal(err)
	}
	if n := len(errorsOf(play.Findings)); n != 0 {
		t.Errorf("view findings repeat the stream errors: %v", errorsOf(play.Findings))
	}
	if errs := errorsOf(play.Detail.Stream.Findings); len(errs) != 1 || !strings.Contains(errs[0], "502") {
		t.Errorf("stream errors: %v", errs)
	}
}

func TestNameModeSendsGivenHost(t *testing.T) {
	fr, srv := newFakeServer(t, faults{})
	// localhost is a name, not an IP, so the emulator sends it as Host
	s := session(t, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1))
	start := s.Start(context.Background())
	if errs := errorsOf(start.Findings); len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	for _, r := range fr.requests {
		if !strings.HasPrefix(r.Host, "localhost:") {
			t.Errorf("request sent with Host %q, want the given name", r.Host)
		}
	}
}

func TestNoContentLengthIsAnError(t *testing.T) {
	_, srv := newFakeServer(t, faults{noLength: true})
	s := session(t, srv.URL)
	start := s.Start(context.Background())
	if errs := errorsOf(start.Findings); !containsText(errs, "no Content-Length") {
		t.Errorf("want a Content-Length error, got %v", errs)
	}
}

func TestUnknownRadioRedirectIsAnError(t *testing.T) {
	_, srv := newFakeServer(t, faults{appRedirect: true})
	s := session(t, srv.URL)
	start := s.Start(context.Background())
	if errs := errorsOf(start.Findings); !containsText(errs, "web interface") {
		t.Errorf("want a web interface error, got %v", errs)
	}
}

func TestHTTPSInXMLIsAnError(t *testing.T) {
	_, srv := newFakeServer(t, faults{httpsURL: true})
	s := session(t, srv.URL)
	start := s.Start(context.Background())
	if errs := errorsOf(start.Findings); !containsText(errs, "https") {
		t.Errorf("want an https error, got %v", errs)
	}
}

func containsText(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// A podcast: the directory opens its shows, a show its episodes, and an episode is looked up with
// sSearchtype=5 and checked like a station.
func TestPodcastWalk(t *testing.T) {
	fr, srv := newFakeServer(t, faults{})
	s := session(t, srv.URL)
	ctx := context.Background()
	start := s.Start(ctx)
	if errs := errorsOf(start.Findings); len(errs) > 0 {
		t.Fatalf("start page errors: %v", errs)
	}
	podcasts, err := s.Open(ctx, start, 1) // the Podcasts directory
	if err != nil {
		t.Fatal(err)
	}
	if errs := errorsOf(podcasts.Findings); len(errs) > 0 || len(podcasts.Items) != 2 || podcasts.Items[1].Type != "ShowOnDemand" {
		t.Fatalf("podcast directory: items %+v, errors %v", podcasts.Items, errs)
	}
	show, err := s.Open(ctx, podcasts, 1) // the show
	if err != nil {
		t.Fatal(err)
	}
	if errs := errorsOf(show.Findings); len(errs) > 0 || len(show.Items) != 2 || show.Items[1].Type != "ShowEpisode" {
		t.Fatalf("show episodes: items %+v, errors %v", show.Items, errs)
	}
	ep, err := s.Open(ctx, show, 1) // the episode
	if err != nil {
		t.Fatal(err)
	}
	if ep.Detail == nil || ep.Detail.Stream == nil || len(errorsOf(ep.Detail.Stream.Findings)) > 0 {
		t.Fatalf("episode detail: %+v", ep.Detail)
	}
	search := fr.seen("sSearchtype=5&Search=5X1")
	if len(search) != 1 || search[0].URL.Query().Get("mac") != testID.MAC {
		t.Errorf("episode search: %v", search)
	}
}
