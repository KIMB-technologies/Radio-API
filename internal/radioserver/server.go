// Package radioserver is the route of the Radio-API for radios: every path that is not /api/ or /app/.
// It identifies the radio as the legacy index.php and stream.php did: by its MAC (old XML radios, the
// mac parameter) or its R-ID (new JSON radios, the Authorization header). The radio is registered on
// first contact and passed to the XML or JSON adapter. The stream route proxies the audio of an item
// or episode through the server.
package radioserver

import (
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// streamPath is the stream route of the legacy app.
const streamPath = "/stream.php"

// unauthorizedText is the answer of a request without a valid MAC or R-ID (legacy Auth).
const unauthorizedText = "Unauthorized, no valid Mac or RadioID given!"

// encryptedToken answers the login a legacy XML radio makes before it asks for its list.
const encryptedToken = "<EncryptedToken>3a3f5ac48a1dab4e</EncryptedToken>"

var (
	// loginPath is the login of old radios, with or without the mac parameter (legacy index.php).
	loginPath = regexp.MustCompile(`^/setupapp/[A-Za-z0-9\-_]+/asp/BrowseXML/loginXML\.asp`)
	// macPattern and ridPattern are the forms of a MAC (XML radios) and an R-ID (JSON radios), as legacy Id.
	macPattern = regexp.MustCompile(`^[0-9a-f]{28,40}$`)
	ridPattern = regexp.MustCompile(`^[0-9A-Z]{10,20}$`)
)

// Options are the dependencies of the radio route.
type Options struct {
	Service *service.Service // identifies radios and answers the stream route
	XML     http.Handler     // the XML protocol (xmlapi.NewHandler)
	JSON    http.Handler     // the JSON protocol (jsonapi.NewHandler)
	// Client streams the audio of the stream route. It must be the client of the service.
	Client *http.Client
}

// Server is the radio route. It implements http.Handler.
type Server struct {
	svc    *service.Service
	xml    http.Handler
	json   http.Handler
	client *http.Client
}

// New returns the radio route.
func New(o Options) http.Handler {
	return &Server{svc: o.Service, xml: o.XML, json: o.JSON, client: o.Client}
}

// ServeHTTP answers a request of a radio.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if loginPath.MatchString(r.URL.Path) && !q.Has("mac") {
		radioapi.Send(w, "text/plain;charset=UTF-8", encryptedToken)
		return
	}

	mac, rid := identify(r)
	if mac == nil && rid == nil {
		s.unauthorized(w, r)
		return
	}
	rd, err := s.svc.RegisterRadio(r.Context(), mac, rid)
	if err != nil {
		log.Printf("radioserver: identify radio: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	r = r.WithContext(radioapi.WithRadio(r.Context(), rd))

	switch {
	case r.URL.Path == streamPath:
		s.stream(w, r, rd)
	case mac != nil:
		s.xml.ServeHTTP(w, r) // old radios identify by MAC and get the XML protocol
	default:
		s.json.ServeHTTP(w, r)
	}
}

// identify returns the MAC of an old radio (mac parameter, checked to be a MAC) or else the R-ID of a new
// radio: the rid parameter, which the stream links of JSON radios carry, or the Authorization header (base64
// of "R-ID:..."). Both are nil if the request has none of them.
func identify(r *http.Request) (mac, rid *string) {
	q := r.URL.Query()
	if m := q.Get("mac"); m != "" && macPattern.MatchString(m) {
		return &m, nil
	}
	if id := q.Get("rid"); id != "" && ridPattern.MatchString(id) {
		return nil, &id
	}
	if h := r.Header.Get("Authorization"); h != "" {
		raw, err := base64.StdEncoding.DecodeString(h)
		if err == nil && strings.Contains(string(raw), ":") {
			id := strings.SplitN(string(raw), ":", 2)[0]
			if ridPattern.MatchString(id) {
				return nil, &id
			}
		}
	}
	return nil, nil
}

// unauthorized answers a request of an unknown radio. A stream request gets 401. Other requests are sent to
// the web interface, unless they say yesStay (then the old plain text answer), as the legacy app did.
func (s *Server) unauthorized(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == streamPath {
		http.Error(w, unauthorizedText, http.StatusUnauthorized)
		return
	}
	if !r.URL.Query().Has("yesStay") {
		http.Redirect(w, r, "/app/", http.StatusSeeOther)
		return
	}
	radioapi.Send(w, "text/plain;charset=UTF-8", unauthorizedText)
}

// stream proxies the audio of a station (id) or of an episode (id and eid) of rd. Unlike the legacy
// stream.php it answers with HTTP status codes, not with XML error bodies.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, rd store.Radio) {
	q := r.URL.Query()
	id, err := parseID(q.Get("id"))
	if err != nil {
		http.Error(w, "no valid id given", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	var st service.Stream
	if q.Has("eid") {
		eid, err := parseID(q.Get("eid"))
		if err != nil {
			http.Error(w, "no valid episode id given", http.StatusBadRequest)
			return
		}
		st, err = s.svc.ProxyEpisode(ctx, rd, id, eid)
		s.streamOrError(w, r, st, err)
		return
	}
	st, err = s.svc.ProxyStation(ctx, rd, id)
	s.streamOrError(w, r, st, err)
}

// streamOrError plays st, or answers the error of the service with its HTTP status code.
func (s *Server) streamOrError(w http.ResponseWriter, r *http.Request, st service.Stream, err error) {
	switch {
	case err == nil:
	case errors.Is(err, service.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
		return
	case errors.Is(err, service.ErrInvalid):
		http.Error(w, "item cannot be streamed", http.StatusBadRequest)
		return
	case errors.Is(err, service.ErrUnsupported):
		http.Error(w, err.Error(), http.StatusNotImplemented)
		return
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioserver: stream: %v", err)
		http.Error(w, "stream could not be loaded", http.StatusBadGateway)
		return
	default:
		log.Printf("radioserver: stream: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := playback.Play(w, r, s.client, st); err != nil {
		log.Printf("radioserver: play %s: %v", st.URL, err)
		http.Error(w, "stream could not be loaded", http.StatusBadGateway)
	}
}

// parseID reads a positive number of digits, as the legacy stream.php accepted.
func parseID(text string) (int, error) {
	if text == "" || strings.Trim(text, "0123456789") != "" {
		return 0, strconv.ErrSyntax
	}
	return strconv.Atoi(text)
}
