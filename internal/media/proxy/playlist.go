package proxy

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// The newer radios play no playlists, and an address in a playlist may be https, which the older ones do not
// play. So the proxy opens a playlist (M3U or PLS) and streams the first address in it that works. HLS is
// another thing, although it has the same types: see hls.go.

const (
	// maxPlaylist is how much of a playlist is read. The playlist of a station has a few lines.
	maxPlaylist = 64 << 10
	// maxPlaylistDepth is how many playlists may follow each other, each named by the one before.
	maxPlaylistDepth = 3
	// maxPlaylistFetches bounds the requests of one stream, over all its playlists.
	maxPlaylistFetches = 8
	// playlistTimeout is how long reading one playlist may take, after its headers.
	playlistTimeout = 10 * time.Second
	// maxAddress is the longest address that is taken from a playlist, and the longest one a playlist may have.
	maxAddress = 8 << 10
)

// errPlaylist means that a playlist has no address that could be tried.
var errPlaylist = errors.New("the playlist has no address of a stream")

// errLongAddress means that an address is longer than maxAddress.
var errLongAddress = errors.New("the address is too long")

// playlistTypes are the types of M3U and PLS playlists.
var playlistTypes = map[string]bool{
	"audio/x-mpegurl":               true,
	"audio/mpegurl":                 true,
	"application/x-mpegurl":         true,
	"application/mpegurl":           true,
	"application/vnd.apple.mpegurl": true,
	"audio/x-scpls":                 true,
	"audio/scpls":                   true,
	"application/pls+xml":           true,
}

// hasPlaylistName reports whether the path of u ends as a playlist does, one of HLS too.
func hasPlaylistName(u *url.URL) bool {
	return u != nil && (IsPlaylistPath(u.Path) || strings.EqualFold(path.Ext(u.Path), ".m3u8"))
}

// IsPlaylistPath reports whether the path p has the extension of an M3U or PLS playlist. The extension of HLS
// (.m3u8) is not one of them.
func IsPlaylistPath(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".m3u", ".pls":
		return true
	}
	return false
}

// isPlaylist reports whether resp is a playlist: by its type, or by its name if the type says nothing.
func isPlaylist(resp *http.Response) bool {
	typ, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	switch {
	case playlistTypes[typ]:
		return true
	case typ == "", typ == "text/plain", typ == "application/octet-stream", typ == "binary/octet-stream":
		return hasPlaylistName(resp.Request.URL)
	}
	return false
}

// opener opens the audio of one stream. fetches counts its requests.
type opener struct {
	client  *http.Client
	header  http.Header // the headers of the radio, for the audio and not for the playlists
	fetches int
}

// open requests rawURL and returns the answer with the audio, whose body the caller closes. A playlist is opened
// and its addresses are tried in order. An answer that is not the audio (an error status, or a type that is not
// media, see checkMedia) is an error. depth is the number of playlists that led to rawURL.
func (o *opener) open(ctx context.Context, rawURL string, depth int) (*http.Response, error) {
	header := o.header
	if u, err := url.Parse(rawURL); err == nil && hasPlaylistName(u) {
		header = nil // a range of the audio is not one of the playlist
	}
	resp, err := o.fetch(ctx, rawURL, header)
	if err != nil {
		return nil, err
	}
	if len(header) > 0 && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotModified && isPlaylist(resp) {
		// a playlist without the name of one: again, without the range
		resp.Body.Close()
		if resp, err = o.fetch(ctx, rawURL, nil); err != nil {
			return nil, err
		}
	}
	if resp.StatusCode != http.StatusOK || !isPlaylist(resp) {
		if err := checkMedia(resp); err != nil {
			resp.Body.Close()
			return nil, err
		}
		return resp, nil
	}

	if len(resp.Request.URL.String()) > maxAddress { // a redirect may lead to any length
		resp.Body.Close()
		return nil, errLongAddress
	}
	text, err := readPlaylist(resp, maxPlaylist)
	if err != nil {
		resp.Body.Close()
		return nil, fmt.Errorf("read playlist: %w", err)
	}
	if isHLS(text) {
		more, err := readPlaylist(resp, maxHLSPlaylist-maxPlaylist)
		if err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("read playlist: %w", err)
		}
		text = append(text, more...)
		if len(text) < maxHLSPlaylist { // else it is not complete
			audio, err := o.openHLS(ctx, text, resp)
			if !errors.Is(err, errHLSFormat) {
				resp.Body.Close()
				return audio, err
			}
		}
		// a radio may still be able to play it
		if err := checkMedia(resp); err != nil {
			resp.Body.Close()
			return nil, err
		}
		resp.Body = &prefixed{Reader: io.MultiReader(bytes.NewReader(text), resp.Body), Closer: resp.Body}
		return resp, nil
	}
	resp.Body.Close()
	if depth == maxPlaylistDepth {
		return nil, errors.New("too many playlists that name each other")
	}

	err = errPlaylist
	var pastEnd *http.Response // an address that is shorter than the Range: maybe the audio, maybe a page
	for _, next := range playlistURLs(text, resp.Request.URL) {
		var audio *http.Response
		if audio, err = o.open(ctx, next, depth+1); err == nil {
			if audio.StatusCode != http.StatusRequestedRangeNotSatisfiable {
				if pastEnd != nil {
					pastEnd.Body.Close()
				}
				return audio, nil
			}
			if pastEnd == nil {
				pastEnd = audio
			} else {
				audio.Body.Close()
			}
		}
		if ctx.Err() != nil || o.fetches >= maxPlaylistFetches {
			break
		}
	}
	if pastEnd != nil {
		return pastEnd, nil
	}
	return nil, err
}

// fetch sends one request, if the stream may send another one.
func (o *opener) fetch(ctx context.Context, rawURL string, header http.Header) (*http.Response, error) {
	if o.fetches >= maxPlaylistFetches {
		return nil, errors.New("too many addresses of the playlist do not work")
	}
	o.fetches++
	return outbound.Fetch(ctx, o.client, http.MethodGet, rawURL, header)
}

// prefixed is a body of which the first part was read already.
type prefixed struct {
	io.Reader
	io.Closer
}

// readPlaylist reads up to limit bytes of the body of resp, for up to playlistTimeout. The body stays open.
func readPlaylist(resp *http.Response, limit int64) ([]byte, error) {
	timer := time.AfterFunc(playlistTimeout, func() { resp.Body.Close() }) // ends the read
	text, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if !timer.Stop() && err == nil {
		err = context.DeadlineExceeded // closed after the read, so the rest is gone
	}
	return text, err
}

// resolve returns the full address of line, an address in a playlist that may be relative to base, the address of
// the playlist.
func resolve(base *url.URL, line string) (string, error) {
	if len(line) > maxAddress {
		return "", errLongAddress
	}
	u, err := base.Parse(line)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// playlistURLs returns the first http and https addresses of an M3U or PLS playlist, in its order, as many as can be
// tried (maxPlaylistFetches). An address may be relative to base, the address of the playlist.
func playlistURLs(text []byte, base *url.URL) []string {
	text = bytes.TrimPrefix(text, []byte("\xef\xbb\xbf")) // the byte order mark
	pls := false
	var out []string
	lines := bufio.NewScanner(bytes.NewReader(text))
	lines.Buffer(nil, maxPlaylist+1)
	for len(out) < maxPlaylistFetches && lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.EqualFold(line, "[playlist]") {
			pls = true
			continue
		}
		if pls {
			key, value, ok := strings.Cut(line, "=") // File1=http://...
			if !ok || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(key)), "file") {
				continue
			}
			line = strings.TrimSpace(value)
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if address, err := resolve(base, line); err == nil && outbound.IsHTTPURL(address) {
			out = append(out, address)
		}
	}
	return out
}
