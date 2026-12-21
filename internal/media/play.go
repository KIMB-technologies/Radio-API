package media

import (
	"fmt"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/media/proxy"
)

// Stream describes the audio a play request answers with.
type Stream struct {
	// URL is the address of the audio itself.
	URL string
	// Proxy streams the audio through the server instead of redirecting to it.
	Proxy bool
	// Resolve follows the redirects of URL once and redirects to the address they end at.
	Resolve bool
}

// Play answers a request to play s: it streams the audio when s.Proxy is set, redirects to the
// resolved address when s.Resolve is set, and redirects to s.URL otherwise.
// If the audio cannot be loaded, Play writes nothing and returns the error, so the caller can answer
// in its own format.
func Play(w http.ResponseWriter, r *http.Request, client *http.Client, s Stream) error {
	if s.Proxy {
		if err := proxy.Stream(w, r, client, s.URL); err != nil {
			return fmt.Errorf("stream: %w", err)
		}
		return nil
	}
	target := s.URL
	if s.Resolve {
		final, err := proxy.FinalURL(r.Context(), client, s.URL)
		if err != nil {
			return fmt.Errorf("final url: %w", err)
		}
		target = final
	}
	http.Redirect(w, r, target, http.StatusFound)
	return nil
}
