package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"kimb-technologies.eu/radio-api/internal/media"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// StreamItem plays the item streamId of radio id: its audio is streamed through the server when the item is
// proxied, else the client is redirected to its address. The utilities of /api/radios/{id}/utils are used by
// all radios: the Radio-API links to this route with the radio_token of the radio.
func (s *Server) StreamItem(w http.ResponseWriter, r *http.Request, id Id, streamId StreamId, params StreamItemParams) {
	rd, ok := s.utilityRadio(w, r, id, params.RadioToken)
	if !ok {
		return
	}
	sid, err := service.ParseStreamID(streamId)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid stream id")
		return
	}
	st, err := s.svc.StreamOf(r.Context(), rd, sid)
	if errors.Is(err, service.ErrOtherRoute) {
		// a Nextcloud station has its own route, which takes the same query
		u := *r.URL
		u.Path = strings.Replace(u.Path, "/utils/stream/", "/utils/nextcloud/", 1)
		u.RawPath = ""
		http.Redirect(w, r, u.RequestURI(), http.StatusFound)
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if st.Proxy {
		var done func()
		r, done = s.startStream(w, r, rd)
		defer done()
	}
	if err := media.Play(w, r, s.svc.HTTPClient(), st); err != nil {
		// Play writes nothing when it fails, so the error can still be answered
		log.Printf("api: stream %s of radio %d: %v", streamId, id, err)
		writeError(w, http.StatusBadGateway, "stream could not be loaded")
	}
}

// startStream registers the stream that answers r, which passes through the server, for the limit of streams of
// rd. The returned request ends when a newer stream of rd takes its place. The caller calls done at the end.
func (s *Server) startStream(w http.ResponseWriter, r *http.Request, rd store.Radio) (streamReq *http.Request, done func()) {
	ctx, end := s.svc.StartStream(r.Context(), rd)
	// A write to a client that is gone blocks for minutes, and the end of the context does not wake it up: the
	// deadline does.
	stop := func() { _ = http.NewResponseController(w).SetWriteDeadline(time.Now()) }
	stopped := make(chan struct{})
	keep := context.AfterFunc(ctx, func() {
		defer close(stopped)
		stop()
	})
	return r.WithContext(ctx), func() {
		// The deadline of a stopped stream must be set before the handler returns: the server then sends the end of
		// the answer, and the client would take the stream as complete. After that w must not be used any more
		// (with HTTP/2 it is a nil pointer, which ends the app).
		if !keep() {
			<-stopped
		} else if ctx.Err() != nil { // ctx ended just now, and keep was faster than the function above
			stop()
		}
		end() // last, since it cancels ctx, and the connection of a complete stream may serve another request
	}
}

// utilityRadio returns radio id for a request of the utilities (streams and logos). A request with a
// radio_token is the radio itself: the token must belong to a known radio, which must be id, and no other
// token is read. Any other request needs a token of the owner of the radio, or of an admin. A radio is never
// created here. Other query parameters, such as the mac an XML radio adds, are ignored.
func (s *Server) utilityRadio(w http.ResponseWriter, r *http.Request, id int, token *string) (store.Radio, bool) {
	if token == nil {
		rd, _, ok := s.ownRadioUser(w, r, id)
		return rd, ok
	}
	rd, err := s.svc.RadioByToken(r.Context(), *token)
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
