package api

import (
	"net/http"

	"kimb-technologies.eu/radio-api/internal/store"
)

// SearchBrowserStations finds Radio-Browser stations by name, most clicked first, and caches them.
func (s *Server) SearchBrowserStations(w http.ResponseWriter, r *http.Request, params SearchBrowserStationsParams) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	found, err := s.svc.SearchStations(r.Context(), user, params.Name)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, browserStationsJSON(found))
}

// ListRadioBrowserRecent returns the Radio-Browser stations a radio played recently, newest first, for the
// GUI. The last streams belong to the content radio, so a merged radio shows the list of its target.
func (s *Server) ListRadioBrowserRecent(w http.ResponseWriter, r *http.Request, id Id) {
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
