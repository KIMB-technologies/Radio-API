package api

import (
	"net/http"
)

// SetEpisodeFinished marks an episode of a podcast as finished or unread. This is the one change of the
// listening state that the web app makes; the views of a radio only read, except that showing a station
// or an episode changes Recent and the unread state (see the radio views).
func (s *Server) SetEpisodeFinished(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId, episodeId EpisodeId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var body EpisodeFinished
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.svc.SetFinished(r.Context(), rd, itemId, episodeId, body.Finished); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
