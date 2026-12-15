package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KIMB-technologies/Radio-API/internal/outbound"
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
