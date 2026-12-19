// Package radioserver is the route of the Radio-API for radios: every path that is not /api/ or /app/.
// It identifies the radio as the legacy index.php did: by its MAC (old XML radios, the mac parameter) or
// its R-ID (new JSON radios, the Authorization header). The radio is registered on first contact and
// passed to the XML or JSON adapter. Streams are not served here: they are the stream route of
// /api/radios/{id}/utils/stream/{streamId}, which the links of the radios point to.
package radioserver

import (
	"encoding/base64"
	"log"
	"net/http"
	"regexp"
	"strings"

	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/service"
)

// unauthorizedText is the answer of a request without a valid MAC or R-ID (legacy Auth).
const unauthorizedText = "Unauthorized, no valid Mac or RadioID given!"

// encryptedToken answers the login a legacy XML radio makes before it asks for its list.
const encryptedToken = "<EncryptedToken>3a3f5ac48a1dab4e</EncryptedToken>"

// loginPath is the login of old radios, with or without the mac parameter (legacy index.php).
var loginPath = regexp.MustCompile(`^/setupapp/[A-Za-z0-9\-_]+/asp/BrowseXML/loginXML\.asp`)

// Options are the dependencies of the radio route.
type Options struct {
	Service *service.Service // identifies radios
	XML     http.Handler     // the XML protocol (xmlapi.NewHandler)
	JSON    http.Handler     // the JSON protocol (jsonapi.NewHandler)
}

// Server is the radio route. It implements http.Handler.
type Server struct {
	svc  *service.Service
	xml  http.Handler
	json http.Handler
}

// New returns the radio route.
func New(o Options) http.Handler {
	return &Server{svc: o.Service, xml: o.XML, json: o.JSON}
}

// ServeHTTP answers a request of a radio.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if loginPath.MatchString(r.URL.Path) && !r.URL.Query().Has("mac") {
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

	if mac != nil {
		s.xml.ServeHTTP(w, r) // old radios identify by MAC and get the XML protocol
		return
	}
	s.json.ServeHTTP(w, r)
}

// identify returns the MAC of an old radio (mac parameter) or else the R-ID of a new radio (the
// Authorization header: base64 of "R-ID:..."). Both are nil if the request has neither.
func identify(r *http.Request) (mac, rid *string) {
	if m := r.URL.Query().Get("mac"); service.ValidMAC(m) {
		return &m, nil
	}
	if h := r.Header.Get("Authorization"); h != "" {
		raw, err := base64.StdEncoding.DecodeString(h)
		if err == nil && strings.Contains(string(raw), ":") {
			id := strings.SplitN(string(raw), ":", 2)[0]
			if service.ValidRID(id) {
				return nil, &id
			}
		}
	}
	return nil, nil
}

// unauthorized answers a request of an unknown radio. Requests are sent to the web interface, unless they
// say yesStay (then the old plain text answer), as the legacy app did.
func (s *Server) unauthorized(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("yesStay") {
		http.Redirect(w, r, "/app/", http.StatusSeeOther)
		return
	}
	radioapi.Send(w, "text/plain;charset=UTF-8", unauthorizedText)
}
