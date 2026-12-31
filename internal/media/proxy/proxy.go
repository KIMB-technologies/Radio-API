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
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

const (
	// maxStreamBytesPerSec caps the sustained bandwidth of one proxied stream (512 KiB/s ≈ 4.1 Mbps),
	// well above audio stream bitrates while preventing a single stream from saturating server egress.
	maxStreamBytesPerSec int64 = 512 << 10
	// streamBurstBytes allows a 1 MiB initial burst so radio players can fill their buffer quickly.
	streamBurstBytes int64 = 1 << 20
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

// checkMedia reports whether resp is an answer to pass on: one with a good status and a media type (see isMedia).
// An answer without a type gets application/octet-stream. A 416 to a Range is passed on too, since it tells the
// radio the length of the audio; its body is not (see Stream).
func checkMedia(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil
	case http.StatusOK, http.StatusPartialContent:
	default:
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && resp.Request.Header.Get("Range") != "" {
			return nil
		}
		return fmt.Errorf("upstream answered %s", resp.Status)
	}
	switch ct := resp.Header.Get("Content-Type"); {
	case ct == "":
		resp.Header.Set("Content-Type", "application/octet-stream")
	case !isMedia(ct):
		return fmt.Errorf("%w: %q", ErrNotMedia, ct)
	}
	return nil
}

// Stream copies the audio at rawURL to w, passing on range and conditional request headers, so seeking works.
// If rawURL is a playlist (M3U or PLS), the audio is that of the first address in it that works (see opener). The
// segments of HLS are joined to one stream (see hls.go).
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

	o := opener{client: client, header: header}
	resp, err := o.open(r.Context(), rawURL, 0)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		// the type and the length are those of an error page, which is not sent
		if v := resp.Header.Get("Content-Range"); v != "" {
			w.Header().Set("Content-Range", v)
		}
		w.WriteHeader(resp.StatusCode)
		return nil
	}
	for _, name := range forwardedResponseHeaders {
		if v := resp.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(resp.StatusCode)
	if resp.StatusCode == http.StatusNotModified || r.Method == http.MethodHead { // the audio may have no end
		return nil
	}
	if w.Header().Get("Content-Length") == "" {
		_ = http.NewResponseController(w).Flush() // a live stream may start with little audio, so send the header now
	}
	_ = CopyStream(r.Context(), w, resp.Body)
	return nil
}

// CopyStream copies a proxied audio stream to dst at the stream bandwidth limit.
func CopyStream(ctx context.Context, dst io.Writer, src io.Reader) error {
	return copyRateLimited(ctx, dst, src, maxStreamBytesPerSec, streamBurstBytes)
}

// copyRateLimited copies src to dst using a token bucket capped at bytesPerSec with an initial burst. Both are
// above zero.
func copyRateLimited(ctx context.Context, dst io.Writer, src io.Reader, bytesPerSec, burst int64) error {
	buf := make([]byte, 32<<10)
	tokens := burst
	last := time.Now()
	for {
		if tokens <= 0 {
			wait := time.Duration(float64(1-tokens) / float64(bytesPerSec) * float64(time.Second))
			if wait < time.Millisecond {
				wait = time.Millisecond
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		now := time.Now()
		if add := int64(now.Sub(last).Seconds() * float64(bytesPerSec)); add > 0 {
			tokens = min(burst, tokens+add)
			last = now
		}
		if tokens <= 0 {
			continue
		}
		chunk := buf
		if int64(len(chunk)) > tokens {
			chunk = chunk[:tokens]
		}
		nr, er := src.Read(chunk)
		if nr > 0 {
			tokens -= int64(nr)
			nw, ew := dst.Write(chunk[:nr])
			if ew != nil {
				return ew
			}
			if nw != nr {
				return io.ErrShortWrite
			}
		}
		if er != nil {
			if er == io.EOF {
				return nil
			}
			return er
		}
	}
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
