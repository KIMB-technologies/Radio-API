// Package xmlapi implements the XML radio protocol of the Radio-API, the answers the legacy PHP Radio-API gives
// to WiFi radios. The routes are defined in radio-xml.yaml, from which api.gen.go (the server interface and the
// routing) is generated. Every path the protocol does not know answers the start page, as the legacy router did.
package xmlapi

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -package xmlapi -generate types,std-http-server -o api.gen.go radio-xml.yaml

import (
	_ "embed"
	"net/http"
	"strings"

	"kimb-technologies.eu/radio-api/internal/radioapi"
)

// Spec is the OpenAPI description of the XML protocol.
//
//go:embed radio-xml.yaml
var Spec []byte

// format is the XML wire format: texts in English unless dlang is ger, and the answer as text/plain. An item
// is searched by Search.asp, with its ID, as the radio asks for it.
var format = radioapi.Format{
	Prefix:      "/xml",
	ContentType: "text/plain;charset=UTF-8",
	Item: func(kind radioapi.Kind, id string, _ bool) string {
		searchType := "3"
		if kind == radioapi.KindEpisode {
			searchType = "5"
		}
		return "/xml/Search.asp?sSearchtype=" + searchType + "&Search=" + id
	},
	Lang: func(r *http.Request) string {
		if r.URL.Query().Get("dlang") == "ger" {
			return "de"
		}
		return "en"
	},
	Write: Write,
}

// server maps the operations of the spec onto the core. The identity (mac) is read by the radio server before a
// request gets here, and the radio is in the request context. The other parameters the radio sends (dlang is
// read by the language, fver and ven are not read) are bound by the generated code and not used here.
type server struct {
	core *radioapi.Core
}

// NewHandler returns the XML protocol routes. The radio must be in the request context (radioapi.WithRadio),
// which the radio server sets after authentication.
func NewHandler(core *radioapi.Core) http.Handler {
	mux := http.NewServeMux()
	HandlerWithOptions(server{core: core}, StdHTTPServerOptions{BaseRouter: mux})
	// Every other path: the search of the radio when it ends in Search.asp (in any case, as the firmware path
	// BrowseXML/Search.asp is the one the spec names), else the start page.
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if search, ok := searchOf(r); ok {
			core.Answer(w, r, format, func(b *radioapi.Builder) (radioapi.Page, error) {
				return b.Search(search)
			})
			return
		}
		core.Answer(w, r, format, func(b *radioapi.Builder) (radioapi.Page, error) {
			return b.Root()
		})
	})
	return mux
}

// answer writes the page that build makes, in the XML format.
func (s server) answer(w http.ResponseWriter, r *http.Request, build func(b *radioapi.Builder) (radioapi.Page, error)) {
	s.core.Answer(w, r, format, build)
}

// RadioStart answers GET /xml with the start page.
func (s server) RadioStart(w http.ResponseWriter, r *http.Request, _ RadioStartParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Root() })
}

// RadioStations answers GET /xml/stations with the stations of the radio.
func (s server) RadioStations(w http.ResponseWriter, r *http.Request, _ RadioStationsParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Section("station") })
}

// RadioPodcasts answers GET /xml/podcasts with the podcasts of the radio.
func (s server) RadioPodcasts(w http.ResponseWriter, r *http.Request, _ RadioPodcastsParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Section("podcast") })
}

// RadioPodcast answers GET /xml/podcast/{id} with the episodes of a podcast.
func (s server) RadioPodcast(w http.ResponseWriter, r *http.Request, id PathId, _ RadioPodcastParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Podcast(id) })
}

// RadioCategory answers GET /xml/category/{id} with the stations (type station), the podcasts (type podcast)
// or, without a type, the favorites of a category.
func (s server) RadioCategory(w http.ResponseWriter, r *http.Request, id PathId, _ RadioCategoryParams) {
	kind, ok := radioapi.TypeOf(r)
	if !ok {
		s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Root() })
		return
	}
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Category(id, kind) })
}

// RadioRecent answers GET /xml/recent with the last streams of the radio.
func (s server) RadioRecent(w http.ResponseWriter, r *http.Request, _ RadioRecentParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Recent() })
}

// RadioOwnStreams answers GET /xml/own-streams with the own streams of the server.
func (s server) RadioOwnStreams(w http.ResponseWriter, r *http.Request, _ RadioOwnStreamsParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.OwnStreams() })
}

// RadioBrowse answers GET /xml/radio-browser with the Radio-Browser directory.
func (s server) RadioBrowse(w http.ResponseWriter, r *http.Request, _ RadioBrowseParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) {
		return b.Browse("", "", radioapi.OffsetOf(r))
	})
}

// RadioBrowseBy answers GET /xml/radio-browser/{by} with a Radio-Browser browse list.
func (s server) RadioBrowseBy(w http.ResponseWriter, r *http.Request, by PathBy, _ RadioBrowseByParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) {
		return b.Browse(by, "", radioapi.OffsetOf(r))
	})
}

// RadioBrowseTerm answers GET /xml/radio-browser/{by}/{term} with a Radio-Browser list for one value.
func (s server) RadioBrowseTerm(w http.ResponseWriter, r *http.Request, by PathBy, term PathTerm, _ RadioBrowseTermParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) {
		return b.Browse(by, term, radioapi.OffsetOf(r))
	})
}

// RadioSearch answers the search of the radio, GET /setupapp/{vendor}/asp/BrowseXML/Search.asp, with the station
// or episode of the ID. The vendor is not read. Without a valid search, the start page.
func (s server) RadioSearch(w http.ResponseWriter, r *http.Request, _ PathVendor, _ RadioSearchParams) {
	search, ok := searchOf(r)
	if !ok {
		s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Root() })
		return
	}
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Search(search) })
}

// searchOf returns the ID of a search of the radio: the path ends in Search.asp (the case of the name is not
// fixed), sSearchtype is 3 or 5 and Search is not empty or 0 (PHP empty).
func searchOf(r *http.Request) (string, bool) {
	if !strings.HasSuffix(strings.ToLower(r.URL.Path), "search.asp") {
		return "", false
	}
	q := r.URL.Query()
	search := q.Get("Search")
	if (q.Get("sSearchtype") != "3" && q.Get("sSearchtype") != "5") || search == "" || search == "0" {
		return "", false
	}
	return search, true
}
