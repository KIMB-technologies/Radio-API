// Package jsonapi implements the JSON radio protocol of the Radio-API, the airable style answers the legacy PHP
// Radio-API gives to radios and apps. The routes are defined in radio-json.yaml, from which api.gen.go (the server
// interface and the routing) is generated. The index is GET /, the other routes are under /frontiersmart. Every
// path the protocol does not know answers the start page, as the legacy router did.
package jsonapi

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -package jsonapi -generate types,std-http-server -o api.gen.go radio-json.yaml

import (
	_ "embed"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/radioapi"
)

// Spec is the OpenAPI description of the JSON protocol.
//
//go:embed radio-json.yaml
var Spec []byte

// format is the JSON wire format: German texts if the Accept-Language header names German, the answer as
// application/json. A station or an episode is opened by the path built from its id chain (frontiersmart, radio
// or episode, and the ID), which the radio joins itself, so the link and the id are the same path.
var format = radioapi.Format{
	Prefix:      "/frontiersmart",
	ContentType: "application/json",
	Item: func(kind radioapi.Kind, id string, play bool) string {
		path := "/frontiersmart/radio/" + id
		if kind == radioapi.KindEpisode {
			path = "/frontiersmart/episode/" + id
		}
		if play {
			path += "/play"
		}
		return path
	},
	Lang:  acceptLanguage,
	Write: Write,
}

// acceptLanguage returns "de" if any entry of the Accept-Language header starts with de, else "en".
func acceptLanguage(r *http.Request) string {
	return i18n.AcceptLanguage(r.Header.Get("Accept-Language"))
}

// server maps the operations of the spec onto the core. The radio (identified by its RID) is in the request
// context, which the radio server sets before a request gets here.
type server struct {
	core *radioapi.Core
}

// exactRoot is the router of the generated routes. The spec's index is the path "/", which the router would take
// for every path, so it is registered as the exact path "/" only; the start page catches the rest.
type exactRoot struct {
	*http.ServeMux
}

// HandleFunc registers a route, with the index as an exact path.
func (m exactRoot) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	if pattern == "GET /" {
		pattern = "GET /{$}"
	}
	m.ServeMux.HandleFunc(pattern, handler)
}

// NewHandler returns the JSON protocol routes. The radio must be in the request context (radioapi.WithRadio),
// which the radio server sets after authentication.
func NewHandler(core *radioapi.Core) http.Handler {
	mux := http.NewServeMux()
	HandlerWithOptions(server{core: core}, StdHTTPServerOptions{BaseRouter: exactRoot{mux}})
	// every other path answers the start page
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		core.Answer(w, r, format, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Root() })
	})
	return mux
}

// answer writes the page that build makes, in the JSON format.
func (s server) answer(w http.ResponseWriter, r *http.Request, build func(b *radioapi.Builder) (radioapi.Page, error)) {
	s.core.Answer(w, r, format, build)
}

// RadioIndex answers GET / with the airable index.
func (s server) RadioIndex(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Index(), nil })
}

// RadioStart answers GET /frontiersmart with the start page.
func (s server) RadioStart(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Root() })
}

// RadioStations answers GET /frontiersmart/stations with the stations of the radio.
func (s server) RadioStations(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Section("station") })
}

// RadioPodcasts answers GET /frontiersmart/podcasts with the podcasts of the radio.
func (s server) RadioPodcasts(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Section("podcast") })
}

// RadioPodcast answers GET /frontiersmart/podcast/{id} with the episodes of a podcast.
func (s server) RadioPodcast(w http.ResponseWriter, r *http.Request, id PathId) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Podcast(id) })
}

// RadioCategory answers GET /frontiersmart/category/{id} with the stations (type station), the podcasts (type
// podcast) or, without a type, the favorites of a category.
func (s server) RadioCategory(w http.ResponseWriter, r *http.Request, id PathId, _ RadioCategoryParams) {
	kind, ok := radioapi.TypeOf(r)
	if !ok {
		s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Root() })
		return
	}
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Category(id, kind) })
}

// RadioRecent answers GET /frontiersmart/recent with the last streams of the radio.
func (s server) RadioRecent(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Recent() })
}

// RadioOwnStreams answers GET /frontiersmart/own-streams with the own streams of the server.
func (s server) RadioOwnStreams(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.OwnStreams() })
}

// RadioBrowse answers GET /frontiersmart/radio-browser with the Radio-Browser directory.
func (s server) RadioBrowse(w http.ResponseWriter, r *http.Request, _ RadioBrowseParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) {
		return b.Browse("", "", radioapi.OffsetOf(r))
	})
}

// RadioBrowseBy answers GET /frontiersmart/radio-browser/{by} with a Radio-Browser browse list.
func (s server) RadioBrowseBy(w http.ResponseWriter, r *http.Request, by PathBy, _ RadioBrowseByParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) {
		return b.Browse(by, "", radioapi.OffsetOf(r))
	})
}

// RadioBrowseTerm answers GET /frontiersmart/radio-browser/{by}/{term} with a Radio-Browser list for one value.
func (s server) RadioBrowseTerm(w http.ResponseWriter, r *http.Request, by PathBy, term PathTerm, _ RadioBrowseTermParams) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) {
		return b.Browse(by, term, radioapi.OffsetOf(r))
	})
}

// RadioStation answers GET /frontiersmart/radio/{id} with the details of a station.
func (s server) RadioStation(w http.ResponseWriter, r *http.Request, id PathId) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Station(id, false) })
}

// RadioStationPlay answers GET /frontiersmart/radio/{id}/play with a redirect to the stream of a station.
func (s server) RadioStationPlay(w http.ResponseWriter, r *http.Request, id PathId) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Station(id, true) })
}

// RadioEpisode answers GET /frontiersmart/episode/{id} with the details of an episode.
func (s server) RadioEpisode(w http.ResponseWriter, r *http.Request, id PathId) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Episode(id, false) })
}

// RadioEpisodePlay answers GET /frontiersmart/episode/{id}/play with a redirect to the stream of an episode.
func (s server) RadioEpisodePlay(w http.ResponseWriter, r *http.Request, id PathId) {
	s.answer(w, r, func(b *radioapi.Builder) (radioapi.Page, error) { return b.Episode(id, true) })
}
