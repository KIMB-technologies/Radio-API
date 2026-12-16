// Package api implements the JSON API under /api/. The routes are defined in openapi.yaml,
// from which api.gen.go (types, server interface, routing) is generated.
package api

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -package api -generate types,std-http-server -o api.gen.go openapi.yaml

import (
	_ "embed"
	"errors"
	"net/http"
	"time"

	"kimb-technologies.eu/radio-api/internal/auth"
	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/outbound"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/store"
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
	// ProxyLocalRange allows proxied streams and podcasts from local and private addresses.
	ProxyLocalRange bool
	// CacheExpire is how long a loaded podcast feed is kept.
	CacheExpire time.Duration
	// Tracker holds the listening state of episodes. It is shared with the radio protocol layer.
	// If nil, the API uses a tracker of its own.
	Tracker *playback.Tracker
}

// Server implements ServerInterface on top of the store.
type Server struct {
	store         *store.Store
	tokenExpire   time.Duration
	allowRegister bool
	now           func() time.Time
	outbound      *http.Client
	podcasts      *podcast.Loader
	browser       *browser.Client
	tracker       *playback.Tracker
}

// New returns the handler for /api/. Routes that do not exist answer with a JSON error.
func New(st *store.Store, opts Options) http.Handler {
	return newServer(st, opts, time.Now)
}

// newServer is New with an injectable clock for tests.
func newServer(st *store.Store, opts Options, now func() time.Time) http.Handler {
	client := outbound.NewClient(opts.ProxyLocalRange)
	tracker := opts.Tracker
	if tracker == nil {
		tracker = playback.NewTracker(st, now)
	}
	s := &Server{
		store:         st,
		tokenExpire:   opts.TokenExpire,
		allowRegister: opts.AllowRegister,
		now:           now,
		outbound:      client,
		podcasts:      podcast.NewLoader(client, opts.CacheExpire),
		browser:       browser.New(client),
		tracker:       tracker,
	}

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

// authenticate returns the user of the request token and the stored hash of the token.
// If the token is missing, unknown or expired, it writes 401 and returns false.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (store.User, string, bool) {
	token := requestToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "missing token")
		return store.User{}, "", false
	}
	hash := auth.HashToken(token)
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
		Id:     rd.ID,
		UserId: rd.UserID,
		Mac:    rd.MAC,
		RId:    rd.RID,
		Code:   rd.Code,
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

// radioFromInput converts the body of a radio write to a stored radio.
func radioFromInput(in RadioInput) store.Radio {
	return store.Radio{UserID: in.UserId, MAC: in.Mac, RID: in.RId}
}
