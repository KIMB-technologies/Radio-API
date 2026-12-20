package emulator

import (
	"bytes"
	"context"
	"encoding/base64"
	"regexp"
	"strings"
	"testing"
)

// itemTitles returns the titles of the items of a view, for messages and comparisons.
func itemTitles(v View) []string {
	var out []string
	for _, it := range v.Items {
		out = append(out, it.Title())
	}
	return out
}

// openTitled opens the item of the view with the title.
func openTitled(t *testing.T, s *Session, v View, title string) View {
	t.Helper()
	for i, it := range v.Items {
		if it.Title() == title {
			nv, err := s.Open(context.Background(), v, i)
			if err != nil {
				t.Fatalf("open %q: %v", title, err)
			}
			return nv
		}
	}
	t.Fatalf("no item %q in %v", title, itemTitles(v))
	return v
}

func TestJSONWalkThroughFakeRadio(t *testing.T) {
	fr, srv := newFakeJSON(t, jsonFaults{})
	s := session(t, srv.URL) // 127.0.0.1: the radio names go to this address
	ctx := context.Background()

	start := s.Start(ctx)
	if errs := errorsOf(start.Findings); len(errs) != 0 {
		t.Fatalf("index errors: %v", errs)
	}
	if !start.Root || start.Previous != "" {
		t.Errorf("the index is the root without a previous page, got root %v previous %q", start.Root, start.Previous)
	}
	if want := []string{"Podcast", "Radio"}; strings.Join(itemTitles(start), ",") != strings.Join(want, ",") {
		t.Fatalf("index items %v, want %v", itemTitles(start), want)
	}

	radio := openTitled(t, s, start, "Radio")
	if errs := errorsOf(radio.Findings); len(errs) != 0 {
		t.Fatalf("start page errors: %v", errs)
	}
	stations := openTitled(t, s, radio, "Radiosender")
	if errs := errorsOf(stations.Findings); len(errs) != 0 {
		t.Fatalf("stations errors: %v", errs)
	}
	play := openTitled(t, s, stations, "Test FM")
	if play.Kind != KindDetail {
		t.Fatalf("a station opens as a detail view, got kind %v", play.Kind)
	}
	if errs := errorsOf(play.Findings); len(errs) != 0 {
		t.Fatalf("station errors: %v", errs)
	}
	if play.Detail.Stream == nil || play.Detail.Stream.URL == "" {
		t.Fatal("the station has no stream check")
	}
	if got := play.Detail.Stream.ContentType; got != "audio/mpeg" {
		t.Errorf("stream type %q, want audio/mpeg", got)
	}
	if play.Detail.Logo == nil || len(errorsOf(play.Detail.Logo.Findings)) != 0 {
		t.Errorf("the logo is not checked, or has errors: %+v", play.Detail.Logo)
	}
	if len(fr.all()) == 0 {
		t.Fatal("the fake radio got no requests")
	}
}

// The station entry has the url of the info page, but the radio requests the path of its id chain. That is
// the request the docs describe, and the one the server answers as the station.
func TestJSONStationIsRequestedByItsIDPath(t *testing.T) {
	fr, srv := newFakeJSON(t, jsonFaults{})
	s := session(t, srv.URL)
	ctx := context.Background()

	stations := openTitled(t, s, openTitled(t, s, s.Start(ctx), "Radio"), "Radiosender")
	openTitled(t, s, stations, "Test FM")

	if n := len(fr.seen("/frontiersmart/radio/?sSearchtype=3&Search=1000")); n != 1 {
		t.Errorf("the station info was requested %d times by its id path, want 1", n)
	}
	if n := len(fr.seen("/?sSearchtype=3&Search=1000")); n != 0 {
		t.Errorf("the station was requested by its url (%d times); the radio does not follow it", n)
	}
	if n := len(fr.seen("/?sSearchtype=3&Search=1000&play")); n != 1 {
		t.Errorf("the play link was requested %d times, want 1", n)
	}
}

// Every API call carries the RID and a token; streams and logos never do; and no XML parameter is added.
func TestJSONHeadersOnAPICallsOnly(t *testing.T) {
	fr, srv := newFakeJSON(t, jsonFaults{})
	s := session(t, srv.URL)
	ctx := context.Background()
	stations := openTitled(t, s, openTitled(t, s, s.Start(ctx), "Radio"), "Radiosender")
	openTitled(t, s, stations, "Test FM")

	tokenAuth := regexp.MustCompile(`^` + regexp.QuoteMeta(testID.RID) + `:[0-9a-f]{32}$`)
	var api, media int
	for _, r := range fr.all() {
		auth := r.Header.Get("Authorization")
		if strings.Contains(r.URL.RawQuery, "mac=") || strings.Contains(r.URL.RawQuery, "fver=") ||
			strings.Contains(r.URL.RawQuery, "dlang=") || strings.Contains(r.URL.RawQuery, "ven=") {
			t.Errorf("the JSON radio sends an XML parameter: %s", r.URL.RequestURI())
		}
		if r.URL.Path == "/stream/radio.mp3" || r.URL.Path == "/logo.png" {
			media++
			if auth != "" {
				t.Errorf("%s carries an Authorization header, the radio sends it on API calls only", r.URL.Path)
			}
			continue
		}
		api++
		raw, err := base64.StdEncoding.DecodeString(auth)
		if err != nil || !tokenAuth.Match(raw) {
			t.Errorf("%s: Authorization %q is not base64 of RID:token", r.URL.RequestURI(), auth)
		}
		if got := r.Header.Get("Accept-Language"); got != "en-US" {
			t.Errorf("%s: Accept-Language %q, want en-US", r.URL.RequestURI(), got)
		}
		if got := r.Header.Get("Accept"); got != "audio/aac;mp3;dash" {
			t.Errorf("%s: Accept %q", r.URL.RequestURI(), got)
		}
	}
	if api == 0 || media == 0 {
		t.Fatalf("expected API and media requests, got %d and %d", api, media)
	}
}

// A podcast is a directory of the list, its episodes are the feed. An episode is followed by its url, and
// its play link is a redirect to the audio.
func TestJSONPodcastEpisodePlays(t *testing.T) {
	fr, srv := newFakeJSON(t, jsonFaults{})
	s := session(t, srv.URL)
	ctx := context.Background()
	radio := openTitled(t, s, s.Start(ctx), "Radio")
	pod := openTitled(t, s, radio, "Podcast")
	feed := openTitled(t, s, pod, "Test Podcast")
	if feed.Kind != KindListing {
		t.Fatalf("a podcast opens as a listing, got kind %v", feed.Kind)
	}
	if errs := errorsOf(feed.Findings); len(errs) != 0 {
		t.Fatalf("podcast errors: %v", errs)
	}
	ep := openTitled(t, s, feed, "Episode One")
	if errs := errorsOf(ep.Findings); len(errs) != 0 {
		t.Fatalf("episode errors: %v", errs)
	}
	if ep.Detail.Stream == nil || ep.Detail.Stream.ContentType != "audio/mpeg" {
		t.Errorf("the episode stream is not checked as audio: %+v", ep.Detail.Stream)
	}
	// the docs say an episode is followed by its url, unlike a station (not verified with a radio)
	if n := len(fr.seen("/?sSearchtype=5&Search=2000X1")); n != 1 {
		t.Errorf("the episode was requested %d times by its url, want 1", n)
	}
	if n := len(fr.seen("/frontiersmart/episode/?sSearchtype=5&Search=2000X1")); n != 0 {
		t.Errorf("the episode was requested by its id path (%d times); the docs say its url is followed", n)
	}
}

func TestJSONBackGoesUpTheHistory(t *testing.T) {
	_, srv := newFakeJSON(t, jsonFaults{})
	s := session(t, srv.URL)
	ctx := context.Background()

	start := s.Start(ctx)
	radio := openTitled(t, s, start, "Radio")          // /index
	stations := openTitled(t, s, radio, "Radiosender") // /list?tid=1
	if stations.Previous != radio.URL {
		t.Fatalf("the stations list goes back to %q, want %q", stations.Previous, radio.URL)
	}

	back, err := s.Back(ctx, stations)
	if err != nil {
		t.Fatal(err)
	}
	if back.URL != radio.URL || back.Root {
		t.Errorf("back went to %q (root %v), want %q", back.URL, back.Root, radio.URL)
	}

	top, err := s.Back(ctx, back)
	if err != nil {
		t.Fatal(err)
	}
	if top.URL != start.URL || !top.Root {
		t.Errorf("back went to %q (root %v), want the index %q", top.URL, top.Root, start.URL)
	}
	if _, err := s.Back(ctx, top); err == nil {
		t.Error("the index has no previous page, back should fail")
	}
}

// A JSON listing has no Previous item, so the XML warning is not given for it.
func TestJSONListingHasNoPreviousWarning(t *testing.T) {
	_, srv := newFakeJSON(t, jsonFaults{})
	s := session(t, srv.URL)
	radio := openTitled(t, s, s.Start(context.Background()), "Radio")
	for _, f := range radio.Findings {
		if strings.Contains(f.Text, "Previous") {
			t.Errorf("unexpected finding %q", f.Text)
		}
	}
}

func TestJSONRefreshKeepsTheHistory(t *testing.T) {
	_, srv := newFakeJSON(t, jsonFaults{})
	s := session(t, srv.URL)
	ctx := context.Background()
	radio := openTitled(t, s, s.Start(ctx), "Radio")
	stations := openTitled(t, s, radio, "Radiosender")
	again, err := s.Refresh(ctx, stations)
	if err != nil {
		t.Fatal(err)
	}
	if again.Previous != radio.URL {
		t.Errorf("refreshed list goes back to %q, want %q", again.Previous, radio.URL)
	}
}

func TestJSONWalkRunsWithoutFailures(t *testing.T) {
	_, srv := newFakeJSON(t, jsonFaults{})
	s := session(t, srv.URL)
	var out bytes.Buffer
	failed, err := RunText(context.Background(), s, DefaultScript(), &out, false)
	if err != nil {
		t.Fatal(err)
	}
	if failed != 0 {
		t.Errorf("%d failed check(s):\n%s", failed, out.String())
	}
}

// TestJSONFaults: each fault of the fake radio gives the finding the emulator reports for it.
func TestJSONFaults(t *testing.T) {
	tests := []struct {
		name   string
		faults jsonFaults
		// where: "index" checks the index, "station" plays the station
		where string
		want  string
	}{
		{"index has the wrong id", jsonFaults{badIndexID: true}, "index", "the index has the id"},
		{"index has no feed service", jsonFaults{noIndexFeed: true}, "index", "no feed service"},
		{"directory URLs are http", jsonFaults{httpNav: true}, "list", "points to an http URL"},
		{"station has no stream", jsonFaults{noStream: true}, "station", "nothing to play"},
		{"stream is an HLS playlist", jsonFaults{hls: true}, "station", "does not support HLS or M3U"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, srv := newFakeJSON(t, tt.faults)
			s := session(t, srv.URL)
			ctx := context.Background()
			var texts []string
			switch tt.where {
			case "index":
				texts = findingTexts(s.Start(ctx).Findings)
			case "list":
				texts = findingTexts(openTitled(t, s, s.Start(ctx), "Radio").Findings)
			case "station":
				stations := openTitled(t, s, openTitled(t, s, s.Start(ctx), "Radio"), "Radiosender")
				play := openTitled(t, s, stations, "Test FM")
				texts = findingTexts(play.Findings)
				if play.Detail.Stream != nil {
					texts = append(texts, findingTexts(play.Detail.Stream.Findings)...)
				}
			}
			if !containsText(texts, tt.want) {
				t.Errorf("want a finding with %q, got %v", tt.want, texts)
			}
		})
	}
}

func TestParseJSONKeepsIDDigits(t *testing.T) {
	a, err := ParseJSON([]byte(`{"id":["frontiersmart","radio",1000000],"title":"x","streams":[{"url":"http://a/b","codec":{"name":"MP3"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.ID, "/"); got != "frontiersmart/radio/1000000" {
		t.Errorf("id %q, want the digits of the number", got)
	}
	if a.Codec != "MP3" || len(a.Streams) != 1 || a.Streams[0].URL != "http://a/b" {
		t.Errorf("streams and codec not read: %+v", a)
	}
}

func TestParseJSONRejectsOtherText(t *testing.T) {
	for _, body := range []string{"", "<html>", "[1,2]", "null"} {
		if _, err := ParseJSON([]byte(body)); err == nil {
			t.Errorf("%q: want an error", body)
		}
	}
}

func TestJSONPathIsConcatenated(t *testing.T) {
	got := jsonPath("https://radio.example", []string{"frontiersmart", "radio", "?sSearchtype=3&Search=1000"})
	want := "https://radio.example/frontiersmart/radio/?sSearchtype=3&Search=1000"
	if got != want {
		t.Errorf("path %q, want %q", got, want)
	}
}
