package access

import (
	"net"
	"net/http"
	"strings"
)

// ClientAddr returns the address of the client as text: X-Real-IP if set, else the TCP peer. The server removes
// X-Real-IP from every request unless TRUST_X_IP_PROTO is on (server.New), so a handler behind it never sees a
// spoofed value.
func ClientAddr(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ClientIP returns the IP of the client that the filters check, or nil if its address is not an IP.
func ClientIP(r *http.Request) net.IP {
	// a link-local IPv6 client has a zone (fe80::1%eth0), which net.ParseIP does not read
	ip, _, _ := strings.Cut(ClientAddr(r), "%")
	return net.ParseIP(ip)
}
