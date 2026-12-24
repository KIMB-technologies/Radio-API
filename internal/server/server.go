package server

import (
	_ "embed"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kimb-technologies.eu/radio-api/internal/access"
	"kimb-technologies.eu/radio-api/internal/media/images"
)

// proxyHeaders are set by a reverse proxy: the client IP and the scheme the client used.
var proxyHeaders = []string{"X-Real-IP", "X-Forwarded-Proto"}

// faviconICO is the icon of the legacy PHP app, served at /favicon.ico.
//
//go:embed favicon.ico
var faviconICO []byte

// New returns the HTTP handler with the route groups, wrapped in request logging and the network filter.
// jsonAPI serves /api/, webUI serves /app/, radio serves every other path (the Radio-API for radios).
// /favicon.ico is answered here, so the radio route does not see it.
// trustProxy (TRUST_X_IP_PROTO) makes the client IP come from X-Real-IP and the scheme from
// X-Forwarded-Proto; enable it only behind a reverse proxy that sets both. Without it, both headers are
// removed from every request, so no handler can read a spoofed value.
func New(filter *access.Filter, logger *log.Logger, trustProxy bool, jsonAPI, webUI, radio http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", jsonAPI)
	mux.Handle("/app/", webUI)
	mux.HandleFunc("/favicon.ico", serveImage(faviconICO, "x-icon"))
	mux.HandleFunc("/logo-default.png", serveImage(images.DefaultPNG, "png"))
	mux.Handle("/", radio)

	return stripProxyHeaders(trustProxy, requestLog(logger, networkFilter(filter, mux)))
}

// serveImage answers an embedded image: the default logo, which the radio links use for an entry without one
// (the legacy logo-default.png), and the favicon.ico. Both are served in every build.
func serveImage(content []byte, imageType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/"+imageType)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		// the radios check the length, and Go only adds one for a body that fits its first buffer
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(content)
		}
	}
}

// stripProxyHeaders removes the proxy headers from the request unless trustProxy is set.
func stripProxyHeaders(trustProxy bool, next http.Handler) http.Handler {
	if trustProxy {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range proxyHeaders {
			r.Header.Del(name)
		}
		next.ServeHTTP(w, r)
	})
}

func networkFilter(filter *access.Filter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a link-local IPv6 client has a zone (fe80::1%eth0), which net.ParseIP does not read
		ip, _, _ := strings.Cut(clientAddr(r), "%")
		if !isLocalHealthCheck(r) && !filter.Allowed(net.ParseIP(ip)) {
			http.Error(w, "Not Allowed!", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// localHealthPath is the health route that the local healthcheck (radio-api healthz) calls.
const localHealthPath = "/api/healthz"

// isLocalHealthCheck reports whether r is the health check from this machine: the route /api/healthz, asked by
// a loopback address. It is the only request that skips ALLOWED_DOMAIN, so the healthcheck works when the
// allowed domains do not include the loopback address. The TCP peer must be loopback, so a remote client
// cannot make itself look local with X-Real-IP. A reverse proxy on this machine is a loopback peer for every
// client, so a trusted X-Real-IP (stripProxyHeaders removed it otherwise) must be loopback too: the proxied
// request of a remote client is filtered as usual.
func isLocalHealthCheck(r *http.Request) bool {
	if r.URL.Path != localHealthPath {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !isLoopback(host) {
		return false
	}
	forwarded := strings.TrimSpace(r.Header.Get("X-Real-IP"))
	return forwarded == "" || isLoopback(forwarded)
}

// isLoopback reports whether host is a loopback IP address.
func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// clientAddr returns the client IP: X-Real-IP if set (stripProxyHeaders removed it unless trusted), else the TCP peer.
func clientAddr(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap gives http.ResponseController access to the original writer (Flush, deadlines).
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func requestLog(logger *log.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()

		// do not log tokens
		c, q := *r.URL, r.URL.Query()
		for _, s := range []string{"radio_token", "mac"} {
			if q.Has(s) {
				q.Set(s, "xxx")
			}
		}
		c.RawQuery = q.Encode()

		next.ServeHTTP(sw, r)

		if r.URL.Path != localHealthPath { // do not log healthz
			logger.Printf("%s %s %s %s %d %s",
				start.Format(time.RFC3339), clientAddr(r), r.Method, &c,
				sw.status, time.Since(start).Round(time.Microsecond))
		}
	})
}
