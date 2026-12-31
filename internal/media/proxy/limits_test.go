package proxy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// TestLargePlaylists: a small playlist can name very many addresses, relative to a long one. This must take neither
// much memory nor much time.
func TestLargePlaylists(t *testing.T) {
	base, _ := url.Parse("https://e.org/" + strings.Repeat("a", 4000) + "/x.m3u8")
	begin := time.Now()

	var master strings.Builder
	for i := 0; master.Len() < maxHLSPlaylist-100; i++ {
		master.WriteString("#EXT-X-STREAM-INF:\nb" + strconv.Itoa(i) + "\n")
	}
	if got, isMaster := hlsVariants([]byte(master.String()), base); !isMaster || len(got) != maxPlaylistFetches {
		t.Errorf("%d variants, want %d", len(got), maxPlaylistFetches)
	}

	if _, err := parseHLS([]byte("#EXTM3U\n"+strings.Repeat("a\n", maxHLSSegments+1)), base); err == nil {
		t.Error("no error for too many segments")
	}
	list, err := parseHLS([]byte("#EXTM3U\n"+strings.Repeat("a\n", maxHLSSegments)), base)
	if err != nil || len(list.segments) != maxHLSSegments {
		t.Errorf("%d segments, %v; want %d", len(list.segments), err, maxHLSSegments)
	}

	if got := playlistURLs([]byte(strings.Repeat("a\n", 10000)), base); len(got) != maxPlaylistFetches {
		t.Errorf("%d addresses, want %d", len(got), maxPlaylistFetches)
	}
	if got := playlistURLs([]byte("https://e.org/"+strings.Repeat("a", maxAddress)+"\n/b"), base); len(got) != 1 || got[0] != "https://e.org/b" {
		t.Errorf("got %d addresses; want the short one only", len(got))
	}
	if d := time.Since(begin); d > 10*time.Second { // was minutes
		t.Errorf("took %v", d)
	}
}

// TestStreamRangePastTheEnd: the 416 of the source reaches the radio with the length, but without the error page. An
// answer 416 that nobody asked for with a Range is an error.
func TestStreamRangePastTheEnd(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Range", "bytes */100")
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		_, _ = w.Write([]byte("<p>"))
	}))
	defer upstream.Close()
	rec, err := play(upstream.URL+"/a.mp3", "bytes=100-")
	if err != nil || rec.Code != http.StatusRequestedRangeNotSatisfiable || rec.Header().Get("Content-Range") != "bytes */100" {
		t.Errorf("code %d, header %v, err %v; want 416 with the length", rec.Code, rec.Header(), err)
	}
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Errorf("the error page was passed on: %q, %q", rec.Header().Get("Content-Type"), rec.Body)
	}
	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	if err := Stream(httptest.NewRecorder(), req, outbound.NewClient(true), upstream.URL+"/a.mp3"); err == nil {
		t.Error("416 without a Range: no error")
	}
}
