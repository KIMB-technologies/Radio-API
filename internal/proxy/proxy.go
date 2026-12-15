// Package proxy streams audio from upstream hosts to radio clients and resolves final stream URLs.
package proxy

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/KIMB-technologies/Radio-API/internal/outbound"
)

// forwardedRequestHeaders are sent from the client to the upstream host.
var forwardedRequestHeaders = []string{"Range", "If-Modified-Since", "If-None-Match"}

// forwardedResponseHeaders are sent from the upstream host to the client.
var forwardedResponseHeaders = []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"}

// Stream copies the audio at rawURL to w, passing on range and conditional request headers, so seeking works.
// It returns an error only if the upstream request fails before anything was written to w. The caller then
// answers with an error status. Errors during the copy are not reported, as the status is already sent.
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

	for _, name := range forwardedResponseHeaders {
		if v := resp.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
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
