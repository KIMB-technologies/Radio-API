package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"kimb-technologies.eu/radio-api/internal/auth"
	"kimb-technologies.eu/radio-api/internal/store"
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// checkUsername returns an error if name cannot be used as username.
func checkUsername(name string) error {
	if !usernamePattern.MatchString(name) {
		return errors.New("username must be 1 to 64 letters, digits, _ . or -")
	}
	return nil
}

// checkPassword returns an error if password is not 8 to 1024 characters long.
func checkPassword(password string) error {
	if n := utf8.RuneCountInString(password); n < 8 || n > 1024 {
		return errors.New("password must be 8 to 1024 characters long")
	}
	return nil
}

// Register creates a user account without admin rights.
func (s *Server) Register(w http.ResponseWriter, r *http.Request) {
	if !s.allowRegister {
		writeError(w, http.StatusForbidden, "registration is disabled")
		return
	}
	var body Credentials
	if !readJSON(w, r, &body) {
		return
	}
	if err := checkUsername(body.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := checkPassword(body.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	user, err := s.store.CreateUser(r.Context(), body.Username, hash, false)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "username already exists")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, userJSON(user))
}

// tokenCookie holds the login token for the Web UI, which cannot read it.
const tokenCookie = "radio_api_token"

// requestToken returns the Bearer token, or the login cookie if there is no Authorization header.
func requestToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if header == "" {
		if c, err := r.Cookie(tokenCookie); err == nil {
			return c.Value
		}
		return ""
	}
	if len(header) < len("Bearer ") || !strings.EqualFold(header[:len("Bearer ")], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(header[len("Bearer "):])
}

// setTokenCookie stores the token in an HttpOnly, Secure, SameSite=Strict cookie.
func setTokenCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{Name: tokenCookie, Value: token, Path: "/", Expires: expires, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}

// clearTokenCookie removes the login cookie.
func clearTokenCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: tokenCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}

// dummyHash is checked for unknown usernames, so that a failed login takes as long as for a known one.
// It is made on first use, as hashing takes a moment.
var dummyHash = sync.OnceValue(func() string {
	h, err := auth.HashPassword("radio-api dummy password")
	if err != nil {
		return ""
	}
	return h
})

// Login checks the credentials and returns a new token, also set as login cookie.
func (s *Server) Login(w http.ResponseWriter, r *http.Request) {
	var body Credentials
	if !readJSON(w, r, &body) {
		return
	}
	user, err := s.store.GetUserByName(r.Context(), body.Username)
	if errors.Is(err, store.ErrNotFound) {
		// hash anyway, so the response time does not reveal which usernames exist
		auth.VerifyPassword(body.Password, dummyHash())
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !auth.VerifyPassword(body.Password, user.PasswordHash) {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	token, err := auth.NewToken()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// stored with second precision, so the returned expiry matches the database
	now := s.now().Truncate(time.Second)
	expires := now.Add(s.tokenExpire)
	if err := s.store.CreateToken(r.Context(), auth.HashToken(token), user.ID, now, expires); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.store.DeleteExpiredTokens(r.Context(), now); err != nil {
		writeStoreError(w, err)
		return
	}
	setTokenCookie(w, token, expires)
	writeJSON(w, http.StatusOK, Session{Token: token, ExpiresAt: expires})
}

// Logout revokes the token used for the request.
func (s *Server) Logout(w http.ResponseWriter, r *http.Request) {
	_, hash, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteToken(r.Context(), hash); err != nil {
		writeStoreError(w, err)
		return
	}
	clearTokenCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// GetMe returns the user of the token.
func (s *Server) GetMe(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, userJSON(user))
}
