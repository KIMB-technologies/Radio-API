package xmlapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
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

// testHandler returns the XML routes on a store with one radio and one station. The Radio-Browser is a
// server that answers nothing, so no request leaves the test.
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
	mac := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rd, err := st.RegisterRadio(ctx, &mac, nil)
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

// get answers a GET of the radio rd (identified by its MAC) with the XML routes.
func get(t *testing.T, h http.Handler, rd store.Radio, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://radio.example"+target, nil)
	req = req.WithContext(radioapi.WithRadio(req.Context(), rd))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestStationsServesXML(t *testing.T) {
	h, rd, _ := testHandler(t)
	rec := get(t, h, rd, "/xml/stations")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain;charset=UTF-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if rec.Header().Get("Cache-Control") != "no-store, no-cache, must-revalidate" {
		t.Fatalf("missing legacy cache headers: %v", rec.Header())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<StationName>Test FM</StationName>") {
		t.Fatalf("station missing:\n%s", body)
	}
}

// The search of the radio is answered on any path that ends in Search.asp, with the item id of the station.
func TestSearchAspPlaysTheStation(t *testing.T) {
	h, rd, id := testHandler(t)
	for _, path := range []string{
		"/setupapp/hama/asp/BrowseXML/Search.asp?sSearchtype=3&Search=" + itoa(id),
		"/setupapp/medion2/asp/BrowseXML/Search.asp?sSearchtype=3&Search=" + itoa(id),
		"/XML/SEARCH.ASP?sSearchtype=3&Search=" + itoa(id),
	} {
		rec := get(t, h, rd, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "http://stream.test/test.mp3") {
			t.Errorf("%s: stream of the station missing:\n%s", path, rec.Body.String())
		}
	}
}

// The Dir links are the readable paths: the XML radio adds its mac to them itself.
func TestDirLinksArePlainPaths(t *testing.T) {
	h, rd, _ := testHandler(t)
	rec := get(t, h, rd, "/xml")
	if !strings.Contains(rec.Body.String(), "<UrlDir>http://radio.example/xml/stations</UrlDir>") {
		t.Fatalf("start page without the plain Dir path of the stations:\n%s", rec.Body.String())
	}
}

// A path of the protocol that is not there answers the start page.
func TestUnknownPathIsTheStartPage(t *testing.T) {
	h, rd, _ := testHandler(t)
	rec := get(t, h, rd, "/xml/nothing-here")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != get(t, h, rd, "/xml").Body.String() {
		t.Fatalf("unknown path is not the start page:\n%s", rec.Body.String())
	}
}

func TestRequestWithoutRadioIsUnauthorized(t *testing.T) {
	h, _, _ := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://radio.example/xml", nil)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
