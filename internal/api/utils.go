package api

import (
	"errors"
	"log"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// StreamItem plays the item streamId of radio id: its audio is streamed through the server when the item is
// proxied, else the client is redirected to its address. The utilities of /api/radios/{id}/utils are used by
// all radios: the Radio-API links to this route with the identity of the radio.
func (s *Server) StreamItem(w http.ResponseWriter, r *http.Request, id Id, streamId StreamId, params StreamItemParams) {
	rd, ok := s.streamRadio(w, r, id, params)
	if !ok {
		return
	}
	sid, err := service.ParseStreamID(streamId)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid stream id")
		return
	}
	st, err := s.svc.StreamOf(r.Context(), rd, sid)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := playback.Play(w, r, s.client, st); err != nil {
		// Play writes nothing when it fails, so the error can still be answered
		log.Printf("api: stream %s of radio %d: %v", streamId, id, err)
		writeError(w, http.StatusBadGateway, "stream could not be loaded")
	}
}

// streamRadio returns radio id for a stream request. A request with the mac or rid parameter is the radio
// itself: the identity must belong to a known radio, which must be id, and no token is read. Any other
// request needs a token of the owner of the radio, or of an admin. A radio is never created here.
func (s *Server) streamRadio(w http.ResponseWriter, r *http.Request, id int, p StreamItemParams) (store.Radio, bool) {
	if p.Mac == nil && p.Rid == nil {
		rd, _, ok := s.ownRadioUser(w, r, id)
		return rd, ok
	}
	if p.Mac != nil && p.Rid != nil {
		writeError(w, http.StatusBadRequest, "give either mac or rid, not both")
		return store.Radio{}, false
	}
	var mac, rid string
	if p.Mac != nil {
		mac = *p.Mac
	}
	if p.Rid != nil {
		rid = *p.Rid
	}
	rd, err := s.svc.RadioByIdentity(r.Context(), mac, rid)
	switch {
	case errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusUnauthorized, "unknown radio")
		return store.Radio{}, false
	case err != nil:
		writeStoreError(w, err)
		return store.Radio{}, false
	case rd.ID != id:
		writeError(w, http.StatusNotFound, "not found")
		return store.Radio{}, false
	}
	return rd, true
}
