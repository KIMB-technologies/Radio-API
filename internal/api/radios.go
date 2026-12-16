package api

import (
	"errors"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/store"
)

// ListOwnRadios returns the radios of the user of the token.
func (s *Server) ListOwnRadios(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	list, err := s.store.ListRadios(r.Context(), &user.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, radiosJSON(list))
}

// ClaimRadio assigns an unclaimed radio, identified by its GUI code, to the user of the token.
func (s *Server) ClaimRadio(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var body Claim
	if !readJSON(w, r, &body) {
		return
	}
	rd, err := s.store.ClaimRadio(r.Context(), user.ID, body.Code)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no radio with this code")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "radio is already claimed")
	case err != nil:
		writeStoreError(w, err)
	default:
		writeJSON(w, http.StatusOK, radioJSON(rd))
	}
}

// DeleteRadio deletes a radio of the user of the token, or any radio for admins.
// Radios of other users answer with 404 so that their existence is not revealed.
func (s *Server) DeleteRadio(w http.ResponseWriter, r *http.Request, id Id) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	rd, err := s.store.GetRadio(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !user.IsAdmin && (rd.UserID == nil || *rd.UserID != user.ID)) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.store.DeleteRadio(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UnclaimRadio removes the user from a radio of the user of the token, or from any radio for admins.
// The radio keeps its stations, podcasts and listening state, but loses its merge.
func (s *Server) UnclaimRadio(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	if err := s.store.UnclaimRadio(r.Context(), rd.ID); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AdminListRadios returns all radios.
func (s *Server) AdminListRadios(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	list, err := s.store.ListRadios(r.Context(), nil)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, radiosJSON(list))
}

// AdminCreateRadio registers a radio with a new GUI code.
func (s *Server) AdminCreateRadio(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body RadioInput
	if !readJSON(w, r, &body) {
		return
	}
	rd, err := s.store.CreateRadio(r.Context(), radioFromInput(body))
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "MAC or R-ID is already registered")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, radioJSON(rd))
}

// AdminUpdateRadio replaces user, MAC and R-ID of a radio. Without a user the radio is unclaimed and loses its merge.
func (s *Server) AdminUpdateRadio(w http.ResponseWriter, r *http.Request, id Id) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body RadioInput
	if !readJSON(w, r, &body) {
		return
	}
	rd, err := s.store.UpdateRadio(r.Context(), id, radioFromInput(body))
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "MAC or R-ID is already registered")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, radioJSON(rd))
}
