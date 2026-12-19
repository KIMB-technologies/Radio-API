package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"kimb-technologies.eu/radio-api/internal/images"
)

// The default logo is served at /logo-default.png, the path the radio links use for an entry without a logo.
func TestDefaultImageIsServed(t *testing.T) {
	rec := httptest.NewRecorder()
	serveImage(images.DefaultPNG, "png")(rec, httptest.NewRequest(http.MethodGet, "/logo-default.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !bytes.Equal(rec.Body.Bytes(), images.DefaultPNG) {
		t.Error("body is not the default image")
	}

	head := httptest.NewRecorder()
	serveImage(images.DefaultPNG, "png")(head, httptest.NewRequest(http.MethodHead, "/logo-default.png", nil))
	if head.Body.Len() != 0 {
		t.Error("HEAD sent a body")
	}
}
