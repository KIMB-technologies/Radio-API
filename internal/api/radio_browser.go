package api

import (
	"net/http"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/store"
)

// SearchBrowserStations finds Radio-Browser stations by name, most clicked first, and caches them.
func (s *Server) SearchBrowserStations(w http.ResponseWriter, r *http.Request, params SearchBrowserStationsParams) {
	if _, _, ok := s.authenticate(w, r); !ok {
		return
	}
	found, err := s.svc.SearchStations(r.Context(), params.Name)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, browserStationsJSON(found))
}

// ListLastStreams returns the Radio-Browser stations a radio played recently, newest first.
// The last streams belong to the content radio, so a merged radio shows the list of its target.
func (s *Server) ListLastStreams(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	list, err := s.svc.BrowserLastStreams(r.Context(), rd)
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
	station, err := s.svc.PlayBrowserStation(r.Context(), rd, uuid)
	if err != nil {
		writeStoreError(w, err)
		return
	}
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
