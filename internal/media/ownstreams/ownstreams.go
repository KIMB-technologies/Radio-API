// Package ownstreams loads the own streams: a JSON list at STREAM_JSON of audio URLs (mp3 or similar, no
// podcast feeds and no shares). The list is the same for all radios of the server. Each entry is a stream
// with the ID of its place in the list, 1 to 999.
//
// The entries are read as the legacy app reads them (legacy/php/classes/OwnStreams.php): a wrong type gives
// the default, not an error, and an invalid URL keeps the entry in the list, marked "(url invalid!)" and
// without a URL, so the IDs of the other entries do not move.
package ownstreams

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/cache"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// MaxStreams is the number of own streams: IDs 1 to 999.
const MaxStreams = 999

// maxListSize bounds the JSON list. A list of 999 entries is far smaller.
const maxListSize = 1 << 20

// fetchTimeout bounds one request for the list.
const fetchTimeout = 20 * time.Second

// Stream is one own stream of the list.
type Stream struct {
	ID    int    // 1 to 999: the place of the entry in the list, plus one
	Name  string // as shown by the radio; "(url invalid!)" is prefixed to names of entries without a valid URL
	URL   string // the stream address, empty for an invalid URL
	Live  bool   // a station (true) or a file that the radio can seek in, shown as an episode (false)
	Proxy bool   // play through this server, so https streams work on the radio
	Logo  string // an http(s) URL, or empty
}

// Parse reads the JSON list of own streams. The text must be an array (an empty array is an empty list);
// each entry is an object with the keys name, url, live, proxy and logo. Entries beyond MaxStreams are not
// read, and their count is returned as the second value so the caller can log it.
func Parse(body []byte) (streams []Stream, cut int, err error) {
	var list []json.RawMessage
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, 0, fmt.Errorf("own streams: not a JSON array: %w", err)
	}
	if len(list) > MaxStreams {
		cut = len(list) - MaxStreams
		list = list[:MaxStreams]
	}
	streams = make([]Stream, 0, len(list))
	for i, raw := range list {
		var item map[string]any
		// an entry that is not an object reads as an empty one, as the legacy app does
		_ = json.Unmarshal(raw, &item)
		streams = append(streams, streamOf(i+1, item))
	}
	return streams, cut, nil
}

// streamOf reads one entry of the list with the ID id.
func streamOf(id int, item map[string]any) Stream {
	s := Stream{ID: id, Live: true}
	if u, ok := item["url"].(string); ok && validURL(u) {
		s.URL = u
	}
	name := "Invalid Name"
	if n, ok := item["name"].(string); ok {
		name = n
	}
	if s.URL == "" {
		name = "(url invalid!)" + name
	}
	s.Name = name
	if v, ok := item["live"].(bool); ok {
		s.Live = v
	}
	if v, ok := item["proxy"].(bool); ok {
		s.Proxy = v
	}
	if l, ok := item["logo"].(string); ok && validURL(l) {
		s.Logo = l
	}
	return s
}

// validURL reports whether s is an absolute http or https URL with a host.
func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// Loader fetches the list and keeps it in memory for the cache lifetime (CACHE_EXPIRE). A failed fetch keeps the
// last list that was read, and is not retried before the lifetime ends, so an unreachable list does not
// make every request wait for it.
type Loader struct {
	url    string
	client *http.Client
	cache  *cache.Cache[[]Stream]

	mu   sync.Mutex // one fetch at a time
	last []Stream   // the last list read without error
}

const listKey = "list"

// NewLoader returns a loader of the list at rawURL, which is an http or https URL. The client should allow local
// addresses, as the list is set by the server's admin (see cmd/radio-api).
func NewLoader(rawURL string, client *http.Client, ttl time.Duration) *Loader {
	return &Loader{url: rawURL, client: client, cache: cache.New[[]Stream](ttl)}
}

// List returns the own streams, fetching the list when the cache has none. The error is for the caller
// to log: the list is still returned then, the last one that was read (empty if there is none).
func (l *Loader) List(ctx context.Context) ([]Stream, error) {
	if s, ok := l.cache.Get(listKey); ok {
		return s, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if s, ok := l.cache.Get(listKey); ok {
		return s, nil
	}
	// not bound to the caller: the result is kept for all radios, so a radio that hangs up must not make the
	// fetch fail. fetchTimeout still ends it.
	streams, err := l.fetch(context.WithoutCancel(ctx))
	if err == nil {
		l.last = streams
	}
	l.cache.Set(listKey, l.last)
	return l.last, err
}

// fetch reads the list from its URL.
func (l *Loader) fetch(ctx context.Context) ([]Stream, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	resp, err := outbound.Fetch(ctx, l.client, http.MethodGet, l.url, http.Header{"Accept": {"application/json"}})
	if err != nil {
		return nil, fmt.Errorf("own streams: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxListSize))
		return nil, fmt.Errorf("own streams: %s answered %s", l.url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxListSize+1))
	if err != nil {
		return nil, fmt.Errorf("own streams: %w", err)
	}
	if len(body) > maxListSize {
		return nil, errors.New("own streams: the list is too large")
	}
	streams, cut, err := Parse(body)
	if err != nil {
		return nil, err
	}
	if cut > 0 {
		log.Printf("own streams: %d entries after the first %d are not used", cut, MaxStreams)
	}
	return streams, nil
}
