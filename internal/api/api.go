// Package api implements the JSON API under /api/. The routes are defined in openapi.yaml,
// from which api.gen.go (types, server interface, routing) is generated.
package api

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -package api -generate types,std-http-server -o api.gen.go openapi.yaml

import (
	_ "embed"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/KIMB-technologies/Radio-API/internal/auth"
	"github.com/KIMB-technologies/Radio-API/internal/store"
)

// openapiSpec is the API description, served at /api/openapi.yaml.
//
//go:embed openapi.yaml
var openapiSpec []byte

// docsIndex is the RapiDoc page at /api/, docsScript the RapiDoc bundle it loads.
//
//go:embed docs/index.html
var docsIndex []byte

//go:embed docs/rapidoc-min.js
var docsScript []byte

// Options configures the JSON API.
type Options struct {
	// TokenExpire is the lifetime of a login token.
	TokenExpire time.Duration
	// AllowRegister enables POST /api/register.
	AllowRegister bool
}

// Server implements ServerInterface on top of the store.
type Server struct {
	store         *store.Store
	tokenExpire   time.Duration
	allowRegister bool
	now           func() time.Time
}

// New returns the handler for /api/. Routes that do not exist answer with a JSON error.
func New(st *store.Store, opts Options) http.Handler {
	return newServer(st, opts.TokenExpire, opts.AllowRegister, time.Now)
}

// newServer is New with an injectable clock for tests.
func newServer(st *store.Store, tokenExpire time.Duration, allowRegister bool, now func() time.Time) http.Handler {
	s := &Server{store: st, tokenExpire: tokenExpire, allowRegister: allowRegister, now: now}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/{$}", serveDocs)
	mux.HandleFunc("GET /api/docs/rapidoc-min.js", serveDocsScript)
	mux.HandleFunc("GET /api/openapi.yaml", serveSpec)
	HandlerWithOptions(s, StdHTTPServerOptions{
		BaseRouter: mux,
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeError(w, http.StatusBadRequest, err.Error())
		},
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	return mux
}

// serveSpec sends the embedded OpenAPI document.
func serveSpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Write(openapiSpec)
}

// serveDocs sends the RapiDoc page.
func serveDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(docsIndex)
}

// serveDocsScript sends the embedded RapiDoc bundle.
func serveDocsScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Write(docsScript)
}

// authenticate returns the user of the Bearer token and the stored hash of the token.
// If the token is missing, unknown or expired, it writes 401 and returns false.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (store.User, string, bool) {
	header := r.Header.Get("Authorization")
	if len(header) < len("Bearer ") || !strings.EqualFold(header[:len("Bearer ")], "Bearer ") {
		writeError(w, http.StatusUnauthorized, "missing bearer token")
		return store.User{}, "", false
	}
	hash := auth.HashToken(strings.TrimSpace(header[len("Bearer "):]))
	user, err := s.store.UserByToken(r.Context(), hash, s.now())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "invalid or expired token")
		return store.User{}, "", false
	}
	if err != nil {
		writeStoreError(w, err)
		return store.User{}, "", false
	}
	return user, hash, true
}

// requireAdmin works like authenticate and also writes 403 for users that are not admins.
func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return store.User{}, false
	}
	if !user.IsAdmin {
		writeError(w, http.StatusForbidden, "admin rights required")
		return store.User{}, false
	}
	return user, true
}

// userJSON converts a stored user to the API type. The password hash is not included.
func userJSON(u store.User) User {
	return User{Id: u.ID, Username: u.Username, IsAdmin: u.IsAdmin}
}

// radioJSON converts a stored radio to the API type.
func radioJSON(rd store.Radio) Radio {
	return Radio{
		Id:       rd.ID,
		UserId:   rd.UserID,
		Mac:      rd.MAC,
		RId:      rd.RID,
		Code:     rd.Code,
		OwnState: rd.OwnState,
	}
}

// radiosJSON converts a list of stored radios; the result is never nil so it encodes as [].
func radiosJSON(list []store.Radio) []Radio {
	out := make([]Radio, 0, len(list))
	for _, rd := range list {
		out = append(out, radioJSON(rd))
	}
	return out
}

// radioFromInput converts the body of a radio write to a stored radio. An omitted own_state is false.
func radioFromInput(in RadioInput) store.Radio {
	rd := store.Radio{UserID: in.UserId, MAC: in.Mac, RID: in.RId}
	if in.OwnState != nil {
		rd.OwnState = *in.OwnState
	}
	return rd
}
