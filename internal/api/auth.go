package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"kimb-technologies.eu/radio-api/internal/access"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/auth"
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

// setTokenCookie stores the token in an HttpOnly, SameSite=Strict cookie. It is not Secure: the server runs
// with or without HTTPS, and a Secure cookie would not come back over plain HTTP.
func setTokenCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{Name: tokenCookie, Value: token, Path: "/", Expires: expires, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

// clearTokenCookie removes the login cookie.
func clearTokenCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: tokenCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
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

// maxLongLifetime is the longest lifetime that the expire parameter of a login may ask for: a year. A token that
// lives longer is a password that never expires, so it is not offered.
const maxLongLifetime = 365 * 24 * time.Hour

// loginLifetime returns the lifetime of a new token: TOKEN_EXPIRE without the expire parameter, else the duration
// it gives. It writes the error and returns false for a value that is not a duration above zero, or above a year.
func (s *Server) loginLifetime(w http.ResponseWriter, expire *string) (time.Duration, bool) {
	if expire == nil {
		return s.tokenExpire, true
	}
	d, err := time.ParseDuration(*expire)
	switch {
	case err != nil || d <= 0:
		writeError(w, http.StatusBadRequest, "expire must be a Go duration above zero, e.g. 720h")
		return 0, false
	case d > maxLongLifetime:
		writeError(w, http.StatusBadRequest, "expire must be at most 8760h")
		return 0, false
	}
	return d, true
}

// Login checks the credentials and returns a new token, also set as login cookie. The expire parameter sets the
// lifetime of the token (see loginLifetime).
func (s *Server) Login(w http.ResponseWriter, r *http.Request, params LoginParams) {
	lifetime, ok := s.loginLifetime(w, params.Expire)
	if !ok {
		return
	}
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
	expires := now.Add(lifetime)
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

// ListUserTokens lists the tokens of a user that have not expired: when each was made and when it expires. The
// tokens themselves are never listed. The user itself or an admin may list them; any other caller gets 403, whether
// or not the user exists, so the ids of the users are not revealed to them.
func (s *Server) ListUserTokens(w http.ResponseWriter, r *http.Request, id Id) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	if !user.IsAdmin && user.ID != id {
		writeError(w, http.StatusForbidden, "only the user itself or an admin may list its tokens")
		return
	}
	if _, err := s.store.GetUser(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	list, err := s.store.ListTokens(r.Context(), id, s.now())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := make([]TokenInfo, 0, len(list))
	for _, t := range list {
		out = append(out, TokenInfo{CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt})
	}
	writeJSON(w, http.StatusOK, out)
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

// ChangeOwnPassword sets a new password for the user of the token, after checking the current one. The other
// tokens of the user are revoked, so a session someone else may hold ends; the token of this request stays.
func (s *Server) ChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	user, hash, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var body PasswordChange
	if !readJSON(w, r, &body) {
		return
	}
	if err := checkPassword(body.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !auth.VerifyPassword(body.CurrentPassword, user.PasswordHash) {
		writeError(w, http.StatusForbidden, "the current password is wrong")
		return
	}
	newHash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.store.ChangePassword(r.Context(), user.ID, newHash, hash); err != nil {
		writeStoreError(w, err)
		return
	}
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

// GetMyIp returns the IP of the client, as the network filters see it.
func (s *Server) GetMyIp(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.authenticate(w, r); !ok {
		return
	}
	var out ClientIp
	if ip := access.ClientIP(r); ip != nil {
		text := ip.String()
		out.Ip = &text
	}
	writeJSON(w, http.StatusOK, out)
}
