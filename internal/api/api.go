// Package api implements the JSON API under /api/. The routes are defined in openapi.yaml,
// from which api.gen.go (types, server interface, routing) is generated.
package api

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -package api -generate types,std-http-server -o api.gen.go openapi.yaml

import (
	"bytes"
	_ "embed"
	"errors"
	"net/http"
	"strconv"
	"time"

	buildinfo "kimb-technologies.eu/radio-api"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/update"
	"kimb-technologies.eu/radio-api/internal/utils/auth"
)

// openapiSpec is the API description, served at /api/openapi.yaml.
//
//go:embed openapi.yaml
var openapiSpec []byte

// specVersion is the version line in the three spec files; withVersion replaces it.
const specVersion = "  version: 0.0.0-dev # placeholder, the app serves this file with its own version\n"

// Options configures the JSON API.
type Options struct {
	// TokenExpire is the lifetime of a login token.
	TokenExpire time.Duration
	// AllowRegister enables POST /api/register.
	AllowRegister bool
	// RadioSpecs are the OpenAPI descriptions of the Radio-API routes by file name (e.g. "radio-xml.yaml"),
	// served at /api/<name> so the docs page can show them.
	RadioSpecs map[string][]byte
	// Texts are the messages of the responses, by language (the names of the directories are translated).
	Texts *i18n.Bundle
	// Updates knows the newest release for /api/version; nil if the update check is off.
	Updates *update.Checker
}

// Server implements ServerInterface. The logic is in the service; the server authenticates, parses
// and writes JSON.
type Server struct {
	store         *store.Store
	svc           *service.Service
	tokenExpire   time.Duration
	allowRegister bool
	now           func() time.Time
	texts         *i18n.Bundle
	updates       *update.Checker
	claims        *claimLimit
}

// New returns the handler for /api/. Routes that do not exist answer with a JSON error.
// st serves accounts and tokens, svc all radio tasks.
func New(st *store.Store, svc *service.Service, opts Options) http.Handler {
	return newServer(st, svc, opts, time.Now)
}

// newServer is New with an injectable clock for tests.
func newServer(st *store.Store, svc *service.Service, opts Options, now func() time.Time) http.Handler {
	s := &Server{
		store:         st,
		svc:           svc,
		tokenExpire:   opts.TokenExpire,
		allowRegister: opts.AllowRegister,
		now:           now,
		texts:         opts.Texts,
		updates:       opts.Updates,
		claims:        newClaimLimit(),
	}

	mux := http.NewServeMux()

	addDocs(mux)
	mux.HandleFunc("GET /api/openapi.yaml", serveStatic(withVersion(openapiSpec), "application/yaml"))
	for name, spec := range opts.RadioSpecs {
		mux.HandleFunc("GET /api/"+name, serveStatic(withVersion(spec), "application/yaml"))
	}
	HandlerWithOptions(s, StdHTTPServerOptions{ // adds the routes of api.gen.go
		BaseRouter: mux,
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeError(w, http.StatusBadRequest, err.Error())
		},
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { // unknown fallback
		writeError(w, http.StatusNotFound, "not found")
	})
	return noSniff(sameOrigin(mux))
}

// sameOrigin refuses requests that change something (all but GET, HEAD and OPTIONS) and that a browser sends for a
// page of another origin. The login cookie is SameSite=Strict, but a page on another port of the same host is the same
// site, so it could act for the user. Browsers say where a request comes from; a client that is no browser, or a
// radio, sends neither Sec-Fetch-Site nor Origin and is not checked. Without Sec-Fetch-Site (plain HTTP), Origin is
// compared with the Host header, so a reverse proxy has to pass that on.
func sameOrigin(next http.Handler) http.Handler {
	check := http.NewCrossOriginProtection()
	check.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "request from a page of another origin")
	}))
	return check.Handler(next)
}

// noSniff makes browsers use the Content-Type of every answer of /api/ as it is, so no answer is read as a page.
func noSniff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// withVersion returns the spec with the version of this build, the one of /api/version, as its info.version.
// It is quoted, so YAML always reads it as a string.
func withVersion(spec []byte) []byte {
	line := "  version: " + strconv.Quote(buildinfo.Current().Version) + "\n"
	return bytes.Replace(spec, []byte(specVersion), []byte(line), 1)
}

// serveStatic answers an embedded file.
func serveStatic(content []byte, mime string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", mime+"; charset=utf-8")
		w.Write(content)
	}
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
		Id:       rd.ID,
		UserId:   rd.UserID,
		Mac:      rd.MAC,
		RId:      rd.RID,
		Code:     rd.Code,
		LastSeen: rd.LastSeen.UTC(),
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
