// Package proxy streams audio from upstream hosts to radio clients and resolves final stream URLs.
package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// forwardedRequestHeaders are sent from the client to the upstream host.
var forwardedRequestHeaders = []string{"Range", "If-Modified-Since", "If-None-Match"}

// forwardedResponseHeaders are sent from the upstream host to the client.
var forwardedResponseHeaders = []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"}

// ErrNotMedia is returned when the upstream answers with a type that is not audio, video or an image. Such an
// answer is not passed on: from this server's origin, an HTML page or a script would run with the login cookie
// of the Web UI.
var ErrNotMedia = errors.New("upstream is not audio, video or an image")

// mediaTypes are the types besides audio/*, video/* and image/* that a stream may have: Ogg, playlists of
// HLS, and streams that do not name their type.
var mediaTypes = map[string]bool{
	"application/ogg":               true,
	"application/octet-stream":      true,
	"binary/octet-stream":           true,
	"application/vnd.apple.mpegurl": true,
	"application/x-mpegurl":         true,
}

// isMedia reports whether the Content-Type value contentType is audio, video, an image (not SVG, which can
// hold a script) or one of mediaTypes.
func isMedia(contentType string) bool {
	typ, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch {
	case typ == "image/svg+xml":
		return false
	case strings.HasPrefix(typ, "audio/"), strings.HasPrefix(typ, "video/"), strings.HasPrefix(typ, "image/"):
		return true
	}
	return mediaTypes[typ]
}

// Stream copies the audio at rawURL to w, passing on range and conditional request headers, so seeking works.
// Only media is passed on (see isMedia): an answer without a type is sent as application/octet-stream, any
// other type is ErrNotMedia. The answer is sent with nosniff and a sandbox policy, so a browser never runs it
// as a page. It returns an error only if the upstream request fails before anything was written to w. The
// caller then answers with an error status. Errors during the copy are not reported, as the status is already sent.
func Stream(w http.ResponseWriter, r *http.Request, client *http.Client, rawURL string) error {
	header := http.Header{}
	for _, name := range forwardedRequestHeaders {
		if v := r.Header.Get(name); v != "" {
			header.Set(name, v)
		}
	}

	resp, err := outbound.Fetch(r.Context(), client, http.MethodGet, rawURL, header)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusNotModified {
		return fmt.Errorf("upstream answered %s", resp.Status)
	}

	if resp.StatusCode != http.StatusNotModified {
		switch ct := resp.Header.Get("Content-Type"); {
		case ct == "":
			resp.Header.Set("Content-Type", "application/octet-stream")
		case !isMedia(ct):
			return fmt.Errorf("%w: %q", ErrNotMedia, ct)
		}
	}

	for _, name := range forwardedResponseHeaders {
		if v := resp.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(resp.StatusCode)
	if resp.StatusCode == http.StatusNotModified {
		return nil
	}
	_, _ = io.Copy(w, resp.Body)
	return nil
}

// FinalURL follows the redirects of rawURL and returns the address that finally answers.
// Only the first bytes are requested, so the stream itself is not downloaded.
func FinalURL(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	header := http.Header{}
	header.Set("Range", "bytes=0-0")
	resp, err := outbound.Fetch(ctx, client, http.MethodGet, rawURL, header)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("stream answered %s", resp.Status)
	}
	return resp.Request.URL.String(), nil
}
