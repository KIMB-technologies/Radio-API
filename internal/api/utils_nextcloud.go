package api

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"kimb-technologies.eu/radio-api/internal/media"
	"kimb-technologies.eu/radio-api/internal/service"
)

// NextcloudItem plays the Nextcloud station streamId of radio id: the audio files of its share, shuffled
// and joined into one stream that the radio plays like a live station (see service.NextcloudStream). The
// stream is answered with the bytes the radio asks for in its Range header; a radio that reconnects
// continues at the byte where it stopped.
func (s *Server) NextcloudItem(w http.ResponseWriter, r *http.Request, id Id, streamId StreamId, params NextcloudItemParams) {
	rd, ok := s.utilityRadio(w, r, id, params.RadioToken)
	if !ok {
		return
	}
	sid, err := service.ParseStreamID(streamId)
	if err != nil || sid.Kind != service.StreamStation {
		writeError(w, http.StatusBadRequest, "invalid stream id")
		return
	}
	restart := ""
	if params.Restart != nil {
		restart = *params.Restart
	}
	plan, err := s.svc.NextcloudStream(r.Context(), rd, sid.ID, nextcloudRange(r), restart)
	if errors.Is(err, service.ErrRange) {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", plan.Session.Total()))
		writeError(w, http.StatusRequestedRangeNotSatisfiable, "requested range not satisfiable")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if plan.Restart != "" {
		// the radio starts again with the same URL: the marker makes the next request start at byte 0
		u := *r.URL
		q := u.Query()
		q.Set("restart", plan.Restart)
		u.RawQuery = q.Encode()
		http.Redirect(w, r, u.RequestURI(), http.StatusFound)
		return
	}

	total := plan.Session.Total()
	h := w.Header()
	h.Set("Content-Type", plan.Session.Kind.ContentType())
	h.Set("Accept-Ranges", "bytes")
	h.Set("Content-Length", strconv.FormatInt(plan.To-plan.From, 10))
	if plan.From > 0 || plan.To < total {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", plan.From, plan.To-1, total))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	if r.Method == http.MethodHead {
		return
	}

	r, done := s.startStream(w, r, rd)
	defer done()
	body := s.svc.NextcloudBody(r.Context(), plan)
	defer body.Close()
	// the radio gets each part as it is read, not when the buffer is full
	writer := flushingWriter{w: w, rc: http.NewResponseController(w)}
	if err := media.CopyStream(r.Context(), writer, body); err != nil && r.Context().Err() == nil {
		log.Printf("api: nextcloud stream of station %d of radio %d: %v", sid.ID, id, err)
	}
}

// nextcloudRange returns the bytes a radio asks for. A range "bytes=N-" or "bytes=N-M" is read as the
// bytes from N (to M). Anything else (no range, a suffix range, several ranges, a bad one) is read as no
// range: the whole stream from byte 0.
func nextcloudRange(r *http.Request) service.NextcloudRequest {
	req := service.NextcloudRequest{From: 0, Last: -1}
	spec, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return req
	}
	first, last, found := strings.Cut(spec, "-")
	if !found || strings.TrimSpace(first) == "" {
		return req
	}
	from, err := strconv.ParseInt(strings.TrimSpace(first), 10, 64)
	if err != nil || from < 0 {
		return req
	}
	req.From = from
	if lastN, err := strconv.ParseInt(strings.TrimSpace(last), 10, 64); err == nil && lastN >= from {
		req.Last = lastN
	}
	return req
}

// flushingWriter writes to w and flushes after each write, so that a live stream reaches the radio at once.
type flushingWriter struct {
	w  io.Writer
	rc *http.ResponseController
}

// Write implements io.Writer.
func (f flushingWriter) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if err == nil {
		_ = f.rc.Flush()
	}
	return n, err
}
