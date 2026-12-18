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

// testHandler returns the JSON routes on a store with one radio and one station.
func testHandler(t *testing.T) (http.Handler, store.Radio) {
	t.Helper()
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

func TestListServesJSONInGerman(t *testing.T) {
	h, rd := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://radio.example/list?tid=1", nil)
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
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Test FM") {
		t.Fatalf("station missing:\n%s", rec.Body.String())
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
