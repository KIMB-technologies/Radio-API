package server

import (
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/KIMB-technologies/Radio-API/internal/access"
)

// New returns the HTTP handler with the route groups, wrapped in request logging and the network filter.
// jsonAPI serves /api/, webUI serves /app/. trustXRealIP makes the client IP come from X-Real-IP; enable it only behind a reverse proxy that sets it.
func New(filter *access.Filter, logger *log.Logger, trustXRealIP bool, jsonAPI, webUI http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", jsonAPI)
	mux.Handle("/app/", webUI)
	mux.Handle("/", placeholder("Radio-API"))

	return requestLog(logger, trustXRealIP, networkFilter(filter, trustXRealIP, mux))
}

// placeholder answers 501 until its route group is implemented.
func placeholder(name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, name+" is not implemented yet", http.StatusNotImplemented)
	})
}

func networkFilter(filter *access.Filter, trustXRealIP bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !filter.Allowed(net.ParseIP(clientAddr(r, trustXRealIP))) {
			http.Error(w, "Not Allowed!", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientAddr returns the client IP, from X-Real-IP only if trustXRealIP is set.
func clientAddr(r *http.Request, trustXRealIP bool) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); trustXRealIP && ip != "" {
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

func requestLog(logger *log.Logger, trustXRealIP bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(sw, r)
		logger.Printf("%s %s %s %s %d %s",
			start.Format(time.RFC3339), clientAddr(r, trustXRealIP), r.Method, r.URL.RequestURI(),
			sw.status, time.Since(start).Round(time.Microsecond))
	})
}
