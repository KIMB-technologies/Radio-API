package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/KIMB-technologies/Radio-API/internal/outbound"
	"github.com/KIMB-technologies/Radio-API/internal/store"
)

// radioBrowserURL is the Radio-Browser API. Its name resolves to several servers, so a failed request is retried.
// Tests replace it with a local server.
var radioBrowserURL = "https://all.api.radio-browser.info"

const (
	radioBrowserSearchLimit = 50
	radioBrowserAttempts    = 3
	radioBrowserTimeout     = 10 * time.Second
	radioBrowserMaxBody     = 5 << 20
	radioBrowserUserAgent   = "Radio-API"
)

var stationIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// browserUUID converts a station ID (32 hex digits) to the dashed UUID that Radio-Browser uses in its paths.
// ok is false for anything else.
func browserUUID(stationID string) (uuid string, ok bool) {
	if !stationIDPattern.MatchString(stationID) {
		return "", false
	}
	id := strings.ToLower(stationID)
	return id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:], true
}

// browserStationID converts a Radio-Browser UUID to a station ID: 32 lowercase hex digits without dashes.
func browserStationID(uuid string) string {
	return strings.ToLower(strings.ReplaceAll(uuid, "-", ""))
}

// upstreamStation is a station as Radio-Browser returns it. Only the fields the app uses are read.
type upstreamStation struct {
	StationUUID string `json:"stationuuid"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Favicon     string `json:"favicon"`
	Language    string `json:"language"`
	Country     string `json:"country"`
	State       string `json:"state"`
	Tags        string `json:"tags"`
}

// cacheStations converts Radio-Browser stations to cache entries, skipping the ones that cannot be played.
func cacheStations(list []upstreamStation, now int64) []store.BrowserStation {
	out := make([]store.BrowserStation, 0, len(list))
	for _, u := range list {
		if b, ok := cacheStation(u, now); ok {
			out = append(out, b)
		}
	}
	return out
}

// cacheStation converts one Radio-Browser station. The description joins language, country, state and tags as the legacy app does.
func cacheStation(u upstreamStation, now int64) (store.BrowserStation, bool) {
	id := browserStationID(u.StationUUID)
	if _, ok := browserUUID(id); !ok || strings.TrimSpace(u.Name) == "" || !isHTTPURL(u.URL) || len(u.URL) > maxBrowserURLLength {
		return store.BrowserStation{}, false
	}
	var parts []string
	for _, p := range []string{u.Language, u.Country, u.State, u.Tags} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	logo := ""
	if isHTTPURL(u.Favicon) && len(u.Favicon) <= maxBrowserURLLength {
		logo = u.Favicon
	}
	return store.BrowserStation{
		UUID:        id,
		Name:        clip(strings.TrimSpace(u.Name), maxBrowserNameLength),
		URL:         u.URL,
		Logo:        logo,
		Description: clip(strings.Join(parts, ", "), maxBrowserDescLength),
		FetchedAt:   now,
	}, true
}

// Limits of the item fields, so that a cached station can be added as a station.
const (
	maxBrowserNameLength = 200
	maxBrowserDescLength = 1000
	maxBrowserURLLength  = 1000
)

// clip shortens s to at most n runes.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// isHTTPURL reports whether raw is an absolute http or https URL.
func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// browserStationsJSON converts cached stations to the API representation.
func browserStationsJSON(list []store.BrowserStation) []BrowserStation {
	out := make([]BrowserStation, 0, len(list))
	for _, b := range list {
		out = append(out, BrowserStation{
			Id:          b.UUID,
			Name:        b.Name,
			Url:         b.URL,
			Logo:        b.Logo,
			Description: b.Description,
		})
	}
	return out
}

// radioBrowserGet calls a Radio-Browser path and decodes the JSON answer into out.
// It tries up to radioBrowserAttempts times, so a failing server can be replaced by another one.
func (s *Server) radioBrowserGet(ctx context.Context, path string, query url.Values, out any) error {
	rawURL := radioBrowserURL + "/json/" + path
	if len(query) > 0 {
		rawURL += "?" + query.Encode()
	}
	var err error
	for range radioBrowserAttempts {
		if err = s.radioBrowserTry(ctx, rawURL, out); err == nil || ctx.Err() != nil {
			return err
		}
	}
	return err
}

// radioBrowserTry sends one GET request to rawURL and decodes the answer into out.
func (s *Server) radioBrowserTry(ctx context.Context, rawURL string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, radioBrowserTimeout)
	defer cancel()

	header := http.Header{"User-Agent": {radioBrowserUserAgent}}
	resp, err := outbound.Fetch(ctx, s.outbound, http.MethodGet, rawURL, header)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("radio-browser answered %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, radioBrowserMaxBody)).Decode(out)
}

// fetchBrowserStations calls a station list path and returns the usable stations, cached.
func (s *Server) fetchBrowserStations(ctx context.Context, path string, query url.Values) ([]store.BrowserStation, error) {
	var list []upstreamStation
	if err := s.radioBrowserGet(ctx, path, query, &list); err != nil {
		return nil, err
	}
	return cacheStations(list, s.now().Unix()), nil
}

// countBrowserClick sends a station click to Radio-Browser in the background, as the legacy app does.
func (s *Server) countBrowserClick(uuid string) {
	rawURL := radioBrowserURL + "/json/url/" + uuid
	go func() {
		var answer json.RawMessage
		if err := s.radioBrowserTry(context.Background(), rawURL, &answer); err != nil {
			log.Printf("api: count click of station %s: %v", uuid, err)
		}
	}()
}

// SearchBrowserStations finds Radio-Browser stations by name, most clicked first, and caches them.
func (s *Server) SearchBrowserStations(w http.ResponseWriter, r *http.Request, params SearchBrowserStationsParams) {
	if _, _, ok := s.authenticate(w, r); !ok {
		return
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	found, err := s.fetchBrowserStations(r.Context(), "stations/search", url.Values{
		"name":       {name},
		"order":      {"clickcount"},
		"limit":      {strconv.Itoa(radioBrowserSearchLimit)},
		"hidebroken": {"true"},
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "Radio-Browser could not be reached")
		return
	}
	if err := s.store.UpsertBrowserStations(r.Context(), found); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, browserStationsJSON(found))
}

// ListLastStreams returns the Radio-Browser stations a radio played recently, newest first.
func (s *Server) ListLastStreams(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	key, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.touch(r.Context(), key, "")

	list, err := s.store.ListLastStreams(r.Context(), rd.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, browserStationsJSON(list))
}

// PlayBrowserStation redirects to the stream of a Radio-Browser station, remembers it in the last streams
// and counts the click at Radio-Browser.
func (s *Server) PlayBrowserStation(w http.ResponseWriter, r *http.Request, id Id, stationId StationId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	uuid, ok := browserUUID(string(stationId))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid station id")
		return
	}
	ctx := r.Context()
	key, err := s.stateRadioID(ctx, rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.touch(ctx, key, "")

	var found []upstreamStation
	if err := s.radioBrowserGet(ctx, "stations/byuuid", url.Values{"uuids": {uuid}}, &found); err != nil {
		writeError(w, http.StatusBadGateway, "Radio-Browser could not be reached")
		return
	}
	stations := cacheStations(found, s.now().Unix())
	if len(stations) == 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	station := stations[0]
	if err := s.store.UpsertBrowserStations(ctx, stations[:1]); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.store.AddLastStream(ctx, rd.ID, station.UUID, s.now().Unix()); err != nil {
		writeStoreError(w, err)
		return
	}
	s.countBrowserClick(uuid)
	http.Redirect(w, r, station.URL, http.StatusFound)
}
