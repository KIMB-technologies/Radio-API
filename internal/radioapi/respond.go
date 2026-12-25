package radioapi

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

type radioKey struct{}

// WithRadio returns a context that carries the radio of the request. The radio
// server sets it after the radio is authenticated.
func WithRadio(ctx context.Context, rd store.Radio) context.Context {
	return context.WithValue(ctx, radioKey{}, rd)
}

// RadioFrom returns the radio stored by WithRadio.
func RadioFrom(ctx context.Context) (store.Radio, bool) {
	rd, ok := ctx.Value(radioKey{}).(store.Radio)
	return rd, ok
}

// Format is one wire format of the Radio-API: the XML and the JSON protocol each define one. It holds what
// differs between the protocols: the path of their routes, the paths of the stations and episodes, the
// language rule and the writer. Everything else is shared.
type Format struct {
	// Prefix is the path of the protocol's routes, with a leading slash: "/xml" or "/frontiersmart". The
	// root page of the protocol is this path.
	Prefix string
	// Item returns the path (with a leading slash) of a station or an episode: its details, or with play,
	// its play. The ID is the item ID, the Radio-Browser UUID (stations) or the episode ID "<podcast>X<nr>",
	// or the number of an own stream that is not live.
	Item        func(kind Kind, id string, play bool) string
	ContentType string                       // Content-Type of the answer
	Lang        func(r *http.Request) string // language of the texts: "en" or "de"
	Write       func(p Page) string          // turns the page into the answer body
}

// Answer writes the page that build makes for the radio of the request, in the format f. build gets a Builder
// with the texts and the links of the request. Without a radio in the context it answers 401; an error of
// build or of the service answers 500.
func (c *Core) Answer(w http.ResponseWriter, r *http.Request, f Format, build func(b *Builder) (Page, error)) {
	rd, ok := RadioFrom(r.Context())
	if !ok {
		http.Error(w, "no radio", http.StatusUnauthorized)
		return
	}
	t := c.textFor(r, f.Lang(r))
	t.Token = tokenQuery(rd)
	b := &Builder{core: c, ctx: r.Context(), rd: rd, t: t, format: f}
	p, err := build(b)
	if err != nil {
		log.Printf("radioapi: %s %s: %s", r.Method, r.URL.Path, service.LogText(err))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	p.finish()
	Send(w, f.ContentType, f.Write(p))
}

// tokenQuery is the query that gives the utility token of the radio to its links to the stream and logo
// routes. Both XML and JSON radios send no identity to these routes, so the token is their only one there.
func tokenQuery(rd store.Radio) string {
	if rd.RadioToken == "" {
		return ""
	}
	return "radio_token=" + url.QueryEscape(rd.RadioToken)
}

// textFor returns the texts of a request. The base URL is the host of the request, as the legacy
// RADIO_DOMAIN is the URL the radio uses. X-Forwarded-Proto reaches this point only if TRUST_X_IP_PROTO is
// set (server.New removes it otherwise).
func (c *Core) textFor(r *http.Request, lang string) Text {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	scheme := "http://"
	if secure {
		scheme = "https://"
	}
	return NewText(c.bundle, lang, scheme+r.Host+"/", secure)
}

// Send writes an answer with the headers of the legacy radio.
func Send(w http.ResponseWriter, contentType, body string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Expires", "Thu, 19 Nov 1981 08:52:00 GMT")
	h.Set("Cache-Control", "no-store, no-cache, must-revalidate")
	h.Set("Pragma", "no-cache")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

// TypeOf reads the type of a category page of the query: "station", "podcast", or "" for both kinds (the
// favorites). Any other value is not a page of the protocols, and ok is false.
func TypeOf(r *http.Request) (kind string, ok bool) {
	switch r.URL.Query().Get("type") {
	case "":
		return "", true
	case "station":
		return "station", true
	case "podcast":
		return "podcast", true
	}
	return "", false
}

// maxOffset is the largest offset of a Radio-Browser page, more than there are stations. A larger one gives maxOffset.
const maxOffset = 1_000_000

// OffsetOf reads the offset of a Radio-Browser page from the query. A value that is not a number gives 0.
func OffsetOf(r *http.Request) int {
	n := 0
	for _, c := range r.URL.Query().Get("offset") {
		if c < '0' || c > '9' {
			return 0
		}
		n = min(n*10+int(c-'0'), maxOffset)
	}
	return n
}
