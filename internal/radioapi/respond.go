package radioapi

import (
	"context"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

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

// Format is one wire format of the legacy protocol. The XML and JSON APIs each
// define one; another format needs only its language rule and writer.
type Format struct {
	JSON        bool                         // JSON format: an empty path shows the airable index
	ContentType string                       // Content-Type of the answer
	Lang        func(r *http.Request) string // language of the texts: "en" or "de"
	Write       func(p Page) string          // turns the page into the answer body
}

// Respond answers a legacy request of the radio in the request context with
// the format f. Without a radio in the context it answers 401.
func (c *Core) Respond(w http.ResponseWriter, r *http.Request, f Format) {
	rd, ok := RadioFrom(r.Context())
	if !ok {
		http.Error(w, "no radio", http.StatusUnauthorized)
		return
	}
	path := r.URL.Path
	if path == "/" {
		path = "" // the legacy URI of the start page is empty
	}
	req := Request{
		Text:  c.textFor(r, f.Lang(r)),
		Path:  path,
		Query: r.URL.Query(),
		JSON:  f.JSON,
	}
	p, err := c.Serve(r.Context(), rd, req)
	if err != nil {
		log.Printf("radioapi: %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	Send(w, f.ContentType, f.Write(p))
}

// otherPath is the path a request of an unknown route is answered with. It is neither "" (which the JSON
// API answers with the airable index) nor "/list" or "/radio-browser", so it gets the start page.
const otherPath = "/index"

// RespondOther answers a request of a path that is no route of the protocol with the start page, as the
// legacy router did for every URI it does not know.
func (c *Core) RespondOther(w http.ResponseWriter, r *http.Request, f Format) {
	other := r.Clone(r.Context())
	other.URL.Path = otherPath
	c.Respond(w, other, f)
}

// textFor returns the texts of a request. The base URL is the host of the
// request, as the legacy RADIO_DOMAIN is the URL the radio uses. X-Forwarded-Proto
// reaches this point only if TRUST_X_IP_PROTO is set (server.New removes it otherwise).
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
