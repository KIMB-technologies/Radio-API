package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/cache"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
)

const (
	// maxWrongClaims is how many wrong codes a user can try to claim, until none was tried for claimPause. The codes
	// of radios imported from the PHP version are short enough to be guessed otherwise.
	maxWrongClaims = 10
	claimPause     = time.Hour
)

// maxClaimUsers is how many users with wrong codes are remembered.
var maxClaimUsers = limit.Server(10000)

// errTooManyClaims means that the user has tried maxWrongClaims wrong codes.
var errTooManyClaims = errors.New("too many wrong codes, try again in an hour")

// claimLimit counts the wrong codes of each user.
type claimLimit struct {
	mu    sync.Mutex // held during a claim, so that parallel ones are counted too
	wrong *cache.Cache[int]
}

func newClaimLimit() *claimLimit {
	return &claimLimit{wrong: cache.NewLimited[int](claimPause, maxClaimUsers, nil)}
}

// claim claims the radio with the code for the user, or returns errTooManyClaims. A code that no radio has, or a radio
// that is claimed already, counts as wrong.
func (l *claimLimit) claim(ctx context.Context, st *store.Store, userID int, code string) (store.Radio, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := strconv.Itoa(userID)
	n, _ := l.wrong.Get(key)
	if n >= maxWrongClaims {
		return store.Radio{}, errTooManyClaims
	}
	rd, err := st.ClaimRadio(ctx, userID, code)
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict) {
		l.wrong.Set(key, n+1)
	}
	return rd, err
}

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

// ClaimRadio assigns an unclaimed radio, identified by its GUI code, to the user of the token. The number of wrong
// codes is limited (see claimLimit).
func (s *Server) ClaimRadio(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var body Claim
	if !readJSON(w, r, &body) {
		return
	}
	rd, err := s.claims.claim(r.Context(), s.store, user.ID, body.Code)
	switch {
	case errors.Is(err, errTooManyClaims):
		writeError(w, http.StatusTooManyRequests, err.Error())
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
	if _, err := s.svc.UserRadio(r.Context(), user, id); err != nil {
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
// The radio keeps its stations, podcasts and listening state, but loses its merges, its allowed networks and its radio_token.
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

// GetAllowedDomain returns the networks a radio may call the Radio-API from, or null.
func (s *Server) GetAllowedDomain(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, AllowedDomain{AllowedDomain: rd.AllowedDomain})
}

// SetAllowedDomain sets the networks a radio may call the Radio-API from. The answer has the list as it is stored.
func (s *Server) SetAllowedDomain(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var body AllowedDomainInput
	if !readJSON(w, r, &body) {
		return
	}
	stored, err := s.svc.SetAllowedDomain(r.Context(), rd, &body.AllowedDomain)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, AllowedDomain{AllowedDomain: stored})
}

// DeleteAllowedDomain removes the limit of a radio to its allowed networks.
func (s *Server) DeleteAllowedDomain(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	if _, err := s.svc.SetAllowedDomain(r.Context(), rd, nil); err != nil {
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

// AdminUpdateRadio replaces user, MAC and R-ID of a radio. A new user (or none) acts as unclaim and claim (store.UpdateRadio).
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
