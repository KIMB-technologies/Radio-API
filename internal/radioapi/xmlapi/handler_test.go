package xmlapi

import (
	"context"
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

// testHandler returns the XML routes on a store with one radio and one station.
func testHandler(t *testing.T) (http.Handler, store.Radio) {
	t.Helper()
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
	if _, err := st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation,
		Type: "radio",
		Name: "Test FM",
		URL:  "http://stream.test/test.mp3",
	}); err != nil {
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
	return NewHandler(core), rd
}

func TestListServesXML(t *testing.T) {
	h, rd := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://radio.example/list?tid=1", nil)
	req = req.WithContext(radioapi.WithRadio(req.Context(), rd))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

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

func TestRequestWithoutRadioIsUnauthorized(t *testing.T) {
	h, _ := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://radio.example/", nil)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
