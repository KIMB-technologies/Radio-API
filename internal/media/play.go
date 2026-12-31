package media

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/media/proxy"
)

// Stream describes the audio a play request answers with.
type Stream struct {
	// URL is the address of the audio itself.
	URL string
	// Proxy streams the audio through the server instead of redirecting to it.
	Proxy bool
}

// Play answers a request to play s: it streams the audio when s.Proxy is set, and redirects to s.URL
// otherwise.
// If the audio cannot be loaded, Play writes nothing and returns the error, so the caller can answer
// in its own format.
func Play(w http.ResponseWriter, r *http.Request, client *http.Client, s Stream) error {
	if s.Proxy {
		if err := proxy.Stream(w, r, client, s.URL); err != nil {
			return fmt.Errorf("stream: %w", err)
		}
		return nil
	}
	http.Redirect(w, r, s.URL, http.StatusFound)
	return nil
}

// CopyStream copies audio to dst with the bandwidth limit of a proxied stream.
func CopyStream(ctx context.Context, dst io.Writer, src io.Reader) error {
	return proxy.CopyStream(ctx, dst, src)
}
