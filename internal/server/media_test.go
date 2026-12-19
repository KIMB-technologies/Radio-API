package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"kimb-technologies.eu/radio-api/internal/images"
)

// The default logo is served at /media/default.png, the path the radio links use for an entry without a logo.
func TestDefaultImageIsServed(t *testing.T) {
	rec := httptest.NewRecorder()
	serveDefaultImage(rec, httptest.NewRequest(http.MethodGet, "/media/default.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !bytes.Equal(rec.Body.Bytes(), images.DefaultPNG) {
		t.Error("body is not the default image")
	}

	head := httptest.NewRecorder()
	serveDefaultImage(head, httptest.NewRequest(http.MethodHead, "/media/default.png", nil))
	if head.Body.Len() != 0 {
		t.Error("HEAD sent a body")
	}
}
