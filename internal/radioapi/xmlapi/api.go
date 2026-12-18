// Package xmlapi implements the XML radio protocol of the Radio-API, the answers
// the legacy PHP Radio-API gives to WiFi radios. The routes are defined in
// radio-xml.yaml, from which api.gen.go (server interface, routing) is generated.
package xmlapi

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -package xmlapi -generate types,std-http-server -o api.gen.go radio-xml.yaml

import (
	_ "embed"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/radioapi"
)

// Spec is the OpenAPI description of the XML protocol.
//
//go:embed radio-xml.yaml
var Spec []byte

// format is the XML wire format: texts in English unless dlang is ger, and
// the answer as text/plain.
var format = radioapi.Format{
	ContentType: "text/plain;charset=UTF-8",
	Lang: func(r *http.Request) string {
		if r.URL.Query().Get("dlang") == "ger" {
			return "de"
		}
		return "en"
	},
	Write: Write,
}

// server maps the operations of the spec onto the core. Every operation takes
// the same legacy parameters, so each reads the raw query as the PHP app did.
type server struct {
	core *radioapi.Core
}

// NewHandler returns the XML protocol routes. The radio must be in the request
// context (radioapi.WithRadio), which the radio server sets after authentication.
func NewHandler(core *radioapi.Core) http.Handler {
	mux := http.NewServeMux()
	// every other path answers the start page, as the legacy router did
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		core.RespondOther(w, r, format)
	})
	return HandlerWithOptions(server{core: core}, StdHTTPServerOptions{BaseRouter: mux})
}

// RadioStart answers GET / with the start page.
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
