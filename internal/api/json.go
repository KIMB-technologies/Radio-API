package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/auth"
)

const (
	// maxJSONBody limits the size of the JSON request bodies (not the import).
	maxJSONBody = 1 << 20
	// maxImportBody limits the size of a JSON import document.
	maxImportBody = 64 << 20
)

// writeJSON sends v as JSON with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api: write response: %v", err)
	}
}

// writeError sends an Error document with the given status code.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, Error{Error: msg})
}

// readJSON decodes exactly one JSON object from the request body into v. Unknown fields are rejected.
// On failure it writes the error response and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeBody(w, r, maxJSONBody, v)
}

// decodeBody is readJSON with a custom size limit.
func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	if _, err := dec.Token(); err != io.EOF {
		writeError(w, http.StatusBadRequest, "request body must contain exactly one JSON object")
		return false
	}
	return true
}

// writeStoreError maps an error of the store to a response. Unexpected errors are logged and answered with 500.
func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict with existing data")
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, auth.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, auth.ErrBusy.Error())
	case errors.Is(err, service.ErrUpstream):
		// the client gets the message only; the log gets the cause
		log.Printf("api: %s", service.LogText(err))
		writeError(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, service.ErrUnsupported):
		writeError(w, http.StatusNotImplemented, err.Error())
	default:
		log.Printf("api: %s", service.LogText(err))
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
