package browser

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/store"
)

// TestStationsOfPlaylists: the address Radio-Browser found in a playlist is used, and only for a playlist.
func TestStationsOfPlaylists(t *testing.T) {
	cases := []struct{ name, url, resolved, want string }{
		{"m3u", "https://example.com/a.M3U?x=1", "http://example.com/a.mp3", "http://example.com/a.mp3"},
		{"pls", "https://example.com/a.pls", "http://example.com/a.mp3", "http://example.com/a.mp3"},
		{"not resolved", "https://example.com/a.m3u", "", "https://example.com/a.m3u"},
		{"resolved to another scheme", "https://example.com/a.m3u", "icy://example.com/a", "https://example.com/a.m3u"},
		{"resolved is too long", "https://example.com/a.m3u", "https://example.com/" + strings.Repeat("a", store.MaxURLLength), "https://example.com/a.m3u"},
		{"audio", "http://example.com/a.mp3", "https://cdn.example.com/a.mp3?token=1", "http://example.com/a.mp3"},
		{"hls", "https://example.com/a.m3u8", "https://example.com/b.m3u8", "https://example.com/a.m3u8"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var list []map[string]string
		for _, c := range cases {
			list = append(list, map[string]string{"name": c.name, "url": c.url, "url_resolved": c.resolved})
		}
		_ = json.NewEncoder(w).Encode(list)
	}))
	defer srv.Close()
	got, err := (&Client{http: srv.Client(), base: srv.URL}).Stations(context.Background(), "stations/search", nil)
	if err != nil || len(got) != len(cases) {
		t.Fatalf("%d stations, %v", len(got), err)
	}
	for i, c := range cases {
		if got[i].URL != c.want {
			t.Errorf("%s: url %q, want %q", c.name, got[i].URL, c.want)
		}
	}
}
