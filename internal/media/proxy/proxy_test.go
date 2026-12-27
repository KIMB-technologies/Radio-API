package proxy

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

func TestStreamForwardsRangeAndBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=2-" {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Content-Range", "bytes 2-5/6")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("cdef"))
	}))
	defer upstream.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/radios/1/stream", nil)
	req.Header.Set("Range", "bytes=2-")
	rec := httptest.NewRecorder()
	if err := Stream(rec, req, outbound.NewClient(true), upstream.URL+"/a.mp3"); err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "cdef" {
		t.Fatalf("code = %d, body = %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Range") != "bytes 2-5/6" || rec.Header().Get("Content-Type") != "audio/mpeg" {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestStreamUpstreamErrorWritesNothing(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	rec := httptest.NewRecorder()
	if err := Stream(rec, req, outbound.NewClient(true), upstream.URL+"/missing.mp3"); err == nil {
		t.Fatal("no error for 404 upstream")
	}
	if rec.Body.Len() != 0 || rec.Code != http.StatusOK {
		t.Fatalf("response was written: code %d, body %q", rec.Code, rec.Body.String())
	}
}

func TestStreamBlocksLocalhostByDefault(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer upstream.Close()

	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	rec := httptest.NewRecorder()
	if err := Stream(rec, req, outbound.NewClient(false), upstream.URL+"/a.mp3"); err == nil {
		t.Fatal("localhost proxied with local ranges disabled")
	}
}

func TestFinalURLFollowsRedirects(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/middle", http.StatusFound)
		case "/middle":
			http.Redirect(w, r, "/live/stream.mp3", http.StatusMovedPermanently)
		default:
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("x"))
		}
	}))
	defer upstream.Close()

	got, err := FinalURL(context.Background(), outbound.NewClient(true), upstream.URL+"/start")
	if err != nil {
		t.Fatalf("FinalURL: %v", err)
	}
	if got != upstream.URL+"/live/stream.mp3" {
		t.Fatalf("final = %s", got)
	}
}

func TestFinalURLErrorStatus(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone", http.StatusGone)
	}))
	defer upstream.Close()

	if _, err := FinalURL(context.Background(), outbound.NewClient(true), upstream.URL+"/x"); err == nil {
		t.Fatal("no error for 410")
	}
}

// A proxied answer that is not media is refused before anything is written, so the server never serves an
// upstream page or script from its own origin.
func TestStreamRefusesNonMedia(t *testing.T) {
	for _, ct := range []string{"text/html", "text/html; charset=utf-8", "application/javascript", "image/svg+xml", "application/xhtml+xml", "text/plain", "nonsense;;"} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", ct)
			_, _ = w.Write([]byte("<script>alert(1)</script>"))
		}))
		req := httptest.NewRequest(http.MethodGet, "/stream", nil)
		rec := httptest.NewRecorder()
		err := Stream(rec, req, outbound.NewClient(true), upstream.URL+"/page")
		upstream.Close()
		if !errors.Is(err, ErrNotMedia) {
			t.Errorf("%s: err = %v, want ErrNotMedia", ct, err)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("%s: body %q was written", ct, rec.Body.String())
		}
	}
}

// Media types pass, with nosniff and the sandbox policy; an answer without a type is sent as octet-stream.
func TestStreamPassesMediaWithNosniff(t *testing.T) {
	for ct, want := range map[string]string{
		"audio/mpeg":                    "audio/mpeg",
		"audio/aacp":                    "audio/aacp",
		"application/ogg":               "application/ogg",
		"video/mp4":                     "video/mp4",
		"image/png":                     "image/png",
		"application/vnd.apple.mpegurl": "application/vnd.apple.mpegurl",
		"":                              "application/octet-stream",
	} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header()["Content-Type"] = []string{ct}
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-MAP:URI=\"a.mp4\"\n")) // for the HLS type; any other body is not read
		}))
		req := httptest.NewRequest(http.MethodGet, "/stream", nil)
		rec := httptest.NewRecorder()
		err := Stream(rec, req, outbound.NewClient(true), upstream.URL+"/a")
		upstream.Close()
		if err != nil {
			t.Errorf("%q: %v", ct, err)
			continue
		}
		h := rec.Header()
		if h.Get("Content-Type") != want || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") == "" {
			t.Errorf("%q: headers %v, want type %q with nosniff and a policy", ct, h, want)
		}
	}
}

func TestCopyRateLimited(t *testing.T) {
	payload := bytes.Repeat([]byte("a"), 200)
	var dst bytes.Buffer
	start := time.Now()
	if err := copyRateLimited(context.Background(), &dst, bytes.NewReader(payload), 1000, 100); err != nil {
		t.Fatalf("copyRateLimited: %v", err)
	}
	if !bytes.Equal(dst.Bytes(), payload) {
		t.Fatalf("copied %d bytes, want %d", dst.Len(), len(payload))
	}
	if elapsed := time.Since(start); elapsed < 80*time.Millisecond {
		t.Errorf("elapsed = %v, expected rate limiting (~100ms)", elapsed)
	}
}
