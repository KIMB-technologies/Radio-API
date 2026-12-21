package jsonapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// testHandler returns the JSON routes on a store with one radio and one station, and a Radio-Browser that
// answers nothing (so no request leaves the test).
func testHandler(t *testing.T) (http.Handler, store.Radio, int) {
	t.Helper()
	browserAPI := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(browserAPI.Close)
	oldURL := browser.DefaultURL
	browser.DefaultURL = browserAPI.URL
	t.Cleanup(func() { browser.DefaultURL = oldURL })

	st, err := store.Open(filepath.Join(t.TempDir(), "radio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	rid := "NAJJG59PI2T0K1L7L5Y8"
	rd, err := st.RegisterRadio(ctx, nil, &rid)
	if err != nil {
		t.Fatal(err)
	}
	station, err := st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation,
		Type: "radio",
		Name: "Test FM",
		URL:  "http://stream.test/test.mp3",
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now
	svc := service.New(service.Options{
		Store:    st,
		Client:   http.DefaultClient,
		Podcasts: podcast.NewLoader(http.DefaultClient, time.Minute),
		Browser:  browser.New(http.DefaultClient),
		Tracker:  playback.NewTracker(st, now),
		Now:      now,
	})
	core := radioapi.New(radioapi.Options{Service: svc})
	return NewHandler(core), rd, station.ID
}

// get answers a GET of the radio rd (identified by its RID header) with the JSON routes.
func get(t *testing.T, h http.Handler, rd store.Radio, target string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://radio.example"+target, nil)
	req = req.WithContext(radioapi.WithRadio(req.Context(), rd))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var doc map[string]any
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("%s: invalid JSON: %v\n%s", target, err, rec.Body.String())
		}
	}
	return rec, doc
}

// entries returns the entries of a list answer.
func entries(t *testing.T, doc map[string]any) []map[string]any {
	t.Helper()
	content, ok := doc["content"].(map[string]any)
	if !ok {
		t.Fatalf("no content in %v", doc)
	}
	var out []map[string]any
	for _, e := range content["entries"].([]any) {
		out = append(out, e.(map[string]any))
	}
	return out
}

// find returns the entry with the title.
func find(t *testing.T, es []map[string]any, title string) map[string]any {
	t.Helper()
	for _, e := range es {
		if e["title"] == title {
			return e
		}
	}
	t.Fatalf("no entry %q in %v", title, es)
	return nil
}

func TestListServesJSONInGerman(t *testing.T) {
	h, rd, _ := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://radio.example/frontiersmart/stations", nil)
	req.Header.Set("Accept-Language", "de-DE,de;q=0.9,en;q=0.8")
	req = req.WithContext(radioapi.WithRadio(req.Context(), rd))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "Test FM") {
		t.Fatalf("station missing:\n%s", rec.Body.String())
	}
}

// The index is the first request of the radio: the two services, both opening the root.
func TestIndexIsTheAirableIndex(t *testing.T) {
	h, rd, _ := testHandler(t)
	rec, doc := get(t, h, rd, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	id := doc["id"].([]any)
	if id[0] != "airable" || id[2] != "index" {
		t.Fatalf("id = %v, want airable/directory/index", id)
	}
	es := entries(t, doc)
	if len(es) != 2 {
		t.Fatalf("entries = %v, want the two services", es)
	}
	for _, e := range es {
		if e["url"] != "http://radio.example/frontiersmart" {
			t.Errorf("service %v links to %v, want the root", e["title"], e["url"])
		}
	}
}

// Following the links of the root: the station of a list opens by the path of its id, and its play by /play.
func TestStationLinksAreTheIDPath(t *testing.T) {
	h, rd, id := testHandler(t)
	_, root := get(t, h, rd, "/frontiersmart/stations")
	st := find(t, entries(t, root), "Test FM")
	if want := []any{"frontiersmart", "radio", float64(id)}; !equalIDs(st["id"], want) {
		t.Fatalf("id = %v, want %v", st["id"], want)
	}
	path := "/frontiersmart/radio/" + itoa(id)
	if st["url"] != "http://radio.example"+path {
		t.Fatalf("url = %v, want the path of the id %s", st["url"], path)
	}

	rec, detail := get(t, h, rd, path)
	if rec.Code != http.StatusOK || detail["id"].([]any)[1] != "radio" {
		t.Fatalf("station %s = %d %v, want a radio", path, rec.Code, detail)
	}
	streams, ok := detail["streams"].([]any)
	if !ok || len(streams) == 0 {
		t.Fatalf("station %s has no streams: %v", path, detail)
	}
	play := streams[0].(map[string]any)["url"]
	if play != "http://radio.example"+path+"/play" {
		t.Fatalf("play link = %v, want %s/play", play, path)
	}

	rec, redirect := get(t, h, rd, path+"/play")
	if rec.Code != http.StatusOK || redirect["id"].([]any)[1] != "redirect" || redirect["url"] != "http://stream.test/test.mp3" {
		t.Fatalf("play = %d %v, want a redirect to the stream", rec.Code, redirect)
	}
}

// An old link, from before the routes were changed, answers the start page or the index, not the station.
func TestOldFormsAreGone(t *testing.T) {
	h, rd, id := testHandler(t)
	_, doc := get(t, h, rd, "/?sSearchtype=3&Search="+itoa(id))
	if id := doc["id"].([]any); id[0] != "airable" {
		t.Errorf("old root search answered %v, want the index", id)
	}
	_, doc = get(t, h, rd, "/frontiersmart/radio/?sSearchtype=3&Search="+itoa(id))
	if id := doc["id"].([]any); id[1] != "directory" {
		t.Errorf("old station path answered %v, want the start page", id)
	}
	_, doc = get(t, h, rd, "/index")
	if id := doc["id"].([]any); id[1] != "directory" || doc["title"] != "List" {
		t.Errorf("/index answered %v (%v), want the start page", id, doc["title"])
	}
}

// A path of the protocol that is not there answers the start page.
func TestUnknownPathIsTheStartPage(t *testing.T) {
	h, rd, _ := testHandler(t)
	rec, doc := get(t, h, rd, "/frontiersmart/nothing-here")
	if rec.Code != http.StatusOK || doc["title"] != "List" {
		t.Fatalf("unknown path = %d %v, want the start page", rec.Code, doc["title"])
	}
	if doc["url"] != "http://radio.example/frontiersmart" {
		t.Errorf("start page url = %v", doc["url"])
	}
}

func TestUnknownStationIsNoItemFound(t *testing.T) {
	h, rd, _ := testHandler(t)
	_, doc := get(t, h, rd, "/frontiersmart/radio/999999")
	es := entries(t, doc)
	if len(es) != 1 || es[0]["title"] != "No item found for this ID!" {
		t.Fatalf("entries = %v, want the not-found message", es)
	}
}

// A Radio-Browser term is one path segment: a slash in it stays escaped, in the page's own URL.
func TestRadioBrowserTermStaysOneSegment(t *testing.T) {
	h, rd, _ := testHandler(t)
	rec, doc := get(t, h, rd, "/frontiersmart/radio-browser/tags/a%2Fb")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if want := "http://radio.example/frontiersmart/radio-browser/tags/a%2Fb"; doc["url"] != want {
		t.Errorf("url = %v, want %s", doc["url"], want)
	}
}

func TestRequestWithoutRadioIsUnauthorized(t *testing.T) {
	h, _, _ := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://radio.example/", nil)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestAcceptLanguageDetectsGerman(t *testing.T) {
	cases := map[string]string{
		"de":          "de",
		"de-AT, en":   "de",
		"en-US,en":    "en",
		"":            "en",
		"fr, de;q=.5": "de",
	}
	for header, want := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if header != "" {
			req.Header.Set("Accept-Language", header)
		}
		if got := acceptLanguage(req); got != want {
			t.Errorf("acceptLanguage(%q) = %q, want %q", header, got, want)
		}
	}
}

// equalIDs reports whether the JSON id chain got is the one want.
func equalIDs(got any, want []any) bool {
	list, ok := got.([]any)
	if !ok || len(list) != len(want) {
		return false
	}
	for i := range want {
		if list[i] != want[i] {
			return false
		}
	}
	return true
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
