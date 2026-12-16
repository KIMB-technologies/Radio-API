package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/store"
)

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
	found, err := s.browser.Stations(r.Context(), "stations/search", url.Values{
		"name":       {name},
		"order":      {"clickcount"},
		"limit":      {strconv.Itoa(browser.SearchLimit)},
		"hidebroken": {"true"},
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "Radio-Browser could not be reached")
		return
	}
	cached := browser.Cache(found, s.now().Unix())
	if err := s.store.UpsertBrowserStations(r.Context(), cached); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, browserStationsJSON(cached))
}

// ListLastStreams returns the Radio-Browser stations a radio played recently, newest first.
// The last streams belong to the content radio, so a merged radio shows the list of its target.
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

	list, err := s.store.ListLastStreams(r.Context(), key)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, browserStationsJSON(list))
}

// PlayBrowserStation redirects to the stream of a Radio-Browser station, remembers it in the last streams
// of the content radio and counts the click at Radio-Browser.
func (s *Server) PlayBrowserStation(w http.ResponseWriter, r *http.Request, id Id, stationId StationId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	uuid, ok := browser.UUID(string(stationId))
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

	found, err := s.browser.Stations(ctx, "stations/byuuid", url.Values{"uuids": {uuid}})
	if err != nil {
		writeError(w, http.StatusBadGateway, "Radio-Browser could not be reached")
		return
	}
	stations := browser.Cache(found, s.now().Unix())
	if len(stations) == 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	station := stations[0]
	if err := s.store.UpsertBrowserStations(ctx, stations[:1]); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.store.AddLastStream(ctx, key, station.UUID, s.now().Unix()); err != nil {
		writeStoreError(w, err)
		return
	}
	s.browser.Click(uuid)
	http.Redirect(w, r, station.URL, http.StatusFound)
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
