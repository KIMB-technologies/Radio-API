// Package jsonapi implements the JSON radio protocol of the Radio-API, the
// airable style answers the legacy PHP Radio-API gives to radios and apps. The
// routes are defined in radio-json.yaml, from which api.gen.go (server
// interface, routing) is generated.
package jsonapi

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -package jsonapi -generate types,std-http-server -o api.gen.go radio-json.yaml

import (
	_ "embed"
	"net/http"
	"strings"

	"kimb-technologies.eu/radio-api/internal/radioapi"
)

// Spec is the OpenAPI description of the JSON protocol.
//
//go:embed radio-json.yaml
var Spec []byte

// format is the JSON wire format: German texts if the Accept-Language header
// names German, the answer as application/json.
var format = radioapi.Format{
	JSON:        true,
	ContentType: "application/json",
	Lang:        acceptLanguage,
	Write:       Write,
}

// acceptLanguage returns "de" if any entry of the Accept-Language header starts
// with de, as the legacy detectLanguage did, else "en".
func acceptLanguage(r *http.Request) string {
	for _, entry := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		entry = strings.TrimSpace(entry)
		if len(entry) > 2 {
			entry = entry[:2]
		}
		if strings.ToLower(entry) == "de" {
			return "de"
		}
	}
	return "en"
}

// server maps the operations of the spec onto the core.
type server struct {
	core *radioapi.Core
}

// NewHandler returns the JSON protocol routes. The radio must be in the request
// context (radioapi.WithRadio), which the radio server sets after authentication.
func NewHandler(core *radioapi.Core) http.Handler {
	mux := http.NewServeMux()
	// every other path answers the start page, as the legacy router did
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		core.RespondOther(w, r, format)
	})
	return HandlerWithOptions(server{core: core}, StdHTTPServerOptions{BaseRouter: mux})
}

// RadioStart answers GET / with the airable index or the start page.
func (s server) RadioStart(w http.ResponseWriter, r *http.Request, _ RadioStartParams) {
	s.core.Respond(w, r, format)
}

// RadioList answers GET /list with a list of stations, podcasts or episodes.
func (s server) RadioList(w http.ResponseWriter, r *http.Request, _ RadioListParams) {
	s.core.Respond(w, r, format)
}

// RadioRecent answers GET /recent with the last streams of the radio.
func (s server) RadioRecent(w http.ResponseWriter, r *http.Request, _ RadioRecentParams) {
	s.core.Respond(w, r, format)
}

// RadioBrowse answers GET /radio-browser with the Radio-Browser directory.
func (s server) RadioBrowse(w http.ResponseWriter, r *http.Request, _ RadioBrowseParams) {
	s.core.Respond(w, r, format)
}
