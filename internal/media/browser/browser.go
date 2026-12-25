// Package browser is the client of the Radio-Browser API (radio-browser.info). It is shared by the JSON API
// and the radio protocol layer, so both use the same servers, retries, limits and station cache.
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/proxy"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// DefaultURL is the Radio-Browser API. Its name resolves to several servers, so a failed request is retried.
// Tests replace it with a local server before calling New.
var DefaultURL = "https://all.api.radio-browser.info"

const (
	// SearchLimit is the number of stations a list or search returns.
	SearchLimit = 50
	// MaxNameLength, MaxDescLength and MaxURLLength are the limits of the item fields,
	// so that a cached station can be added as a station.
	MaxNameLength = 200
	MaxDescLength = 1000
	MaxURLLength  = 1000

	attempts = 3
	timeout  = 10 * time.Second
	maxBody  = 5 << 20
)

var stationIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// Station is a station as Radio-Browser returns it. Only the fields the app uses are read.
type Station struct {
	StationUUID string `json:"stationuuid"`
	Name        string `json:"name"`
	URL         string `json:"url"`          // as Stations returns it, the address to play (see streamURL)
	URLResolved string `json:"url_resolved"` // the audio behind URL, after playlists and redirects
	Favicon     string `json:"favicon"`
	Language    string `json:"language"`
	Country     string `json:"country"`
	State       string `json:"state"`
	Tags        string `json:"tags"`
}

// Entry is a language, tag, country or state as Radio-Browser lists it.
type Entry struct {
	Name string `json:"name"`
	ISO  string `json:"iso_3166_1"`
}

// Client calls Radio-Browser with the HTTP client of the app, so that the network filter applies.
type Client struct {
	http *http.Client
	base string
}

// New returns a client for DefaultURL as it is at the time of the call.
func New(client *http.Client) *Client {
	return &Client{http: client, base: DefaultURL}
}

// Stations calls a station list path such as stations/search and returns the stations. The URL of each is the
// address to play (see streamURL).
func (c *Client) Stations(ctx context.Context, path string, query url.Values) ([]Station, error) {
	var list []Station
	err := c.get(ctx, path, query, &list)
	for i := range list {
		list[i].URL = streamURL(list[i])
	}
	return list, err
}

// Entries calls a list path such as countries or states/<country>/ and returns the entries.
func (c *Client) Entries(ctx context.Context, path string, query url.Values) ([]Entry, error) {
	var list []Entry
	err := c.get(ctx, path, query, &list)
	return list, err
}

// Click counts a click on a station in the background, as the legacy app does. It goes on when ctx ends, and it is
// left out when the user of ctx, or the server, has no fetch slot free: lists and feeds matter more.
func (c *Client) Click(ctx context.Context, uuid string) {
	ctx = limit.WithoutWait(context.WithoutCancel(ctx))
	go func() {
		var answer json.RawMessage
		if err := c.try(ctx, c.base+"/json/url/"+uuid, &answer); err != nil && !errors.Is(err, limit.ErrBusy) {
			log.Printf("browser: count click of station %s: %v", uuid, err)
		}
	}()
}

// get calls a Radio-Browser path and decodes the JSON answer into out.
// It tries up to attempts times, so a failing server can be replaced by another one. A full limit of
// fetches (limit.ErrBusy) is not tried again: the request has waited for its slot already.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	rawURL := c.base + "/json/" + path
	if len(query) > 0 {
		rawURL += "?" + query.Encode()
	}
	var err error
	for range attempts {
		if err = c.try(ctx, rawURL, out); err == nil || ctx.Err() != nil || errors.Is(err, limit.ErrBusy) {
			return err
		}
	}
	return err
}

// try sends one GET request to rawURL and decodes the answer into out.
func (c *Client) try(ctx context.Context, rawURL string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	resp, err := outbound.Fetch(ctx, c.http, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("radio-browser answered %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out)
}

// UUID converts a station ID (32 hex digits) to the dashed UUID that Radio-Browser uses in its paths.
// ok is false for anything else.
func UUID(stationID string) (uuid string, ok bool) {
	if !IsStationID(stationID) {
		return "", false
	}
	id := strings.ToLower(stationID)
	return id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:], true
}

// StationID converts a Radio-Browser UUID to a station ID: 32 lowercase hex digits without dashes.
func StationID(uuid string) string {
	return strings.ToLower(strings.ReplaceAll(uuid, "-", ""))
}

// IsStationID reports whether id has the form of a station ID. The radios can only memorize 32 characters,
// so the dashes of the UUID are removed.
func IsStationID(id string) bool {
	return stationIDPattern.MatchString(id)
}

// Cache converts Radio-Browser stations to cache entries, skipping the ones that cannot be played.
func Cache(list []Station, now int64) []store.BrowserStation {
	out := make([]store.BrowserStation, 0, len(list))
	for _, u := range list {
		if b, ok := CacheStation(u, now); ok {
			out = append(out, b)
		}
	}
	return out
}

// CacheStation converts one Radio-Browser station. The description joins language, country, state and tags as the legacy app does.
func CacheStation(u Station, now int64) (store.BrowserStation, bool) {
	id := StationID(u.StationUUID)
	if _, ok := UUID(id); !ok || strings.TrimSpace(u.Name) == "" || !IsHTTPURL(u.URL) || len(u.URL) > MaxURLLength {
		return store.BrowserStation{}, false
	}
	var parts []string
	for _, p := range []string{u.Language, u.Country, u.State, u.Tags} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	logo := ""
	if IsHTTPURL(u.Favicon) && len(u.Favicon) <= MaxURLLength {
		logo = u.Favicon
	}
	return store.BrowserStation{
		UUID:        id,
		Name:        Clip(strings.TrimSpace(u.Name), MaxNameLength),
		URL:         u.URL,
		Logo:        logo,
		Description: Clip(strings.Join(parts, ", "), MaxDescLength),
		FetchedAt:   now,
	}, true
}

// streamURL returns the address that a radio plays for u. This is URL, but for a playlist the address that
// Radio-Browser found in it, since the newer radios play no playlists. It is not used for other stations: it has
// followed the redirects too, which may end at an address that expires or at https.
func streamURL(u Station) string {
	p, err := url.Parse(u.URL)
	if err == nil && proxy.IsPlaylistPath(p.Path) && IsHTTPURL(u.URLResolved) && len(u.URLResolved) <= MaxURLLength {
		return u.URLResolved
	}
	return u.URL
}

// Clip shortens s to at most n runes.
func Clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// IsHTTPURL reports whether raw is an absolute http or https URL.
func IsHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
