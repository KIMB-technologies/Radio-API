// Package outbound provides the HTTP client for requests that the server sends to other hosts,
// such as podcast feeds and the stream proxy.
package outbound

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// ErrLocalAddress is returned when a request would connect to a local address and PROXY_LOCAL_RANGE is false.
var ErrLocalAddress = errors.New("connection to a local address is not allowed (PROXY_LOCAL_RANGE)")

// UserAgent names this app in every outbound request. Some hosts refuse the default one of Go (upload.wikimedia.org
// answers 403) or none at all (GitHub). The version is not sent.
const UserAgent = "KIMB-technologies/Radio-API/Go"

// maxRedirects bounds the redirects one request may follow.
const maxRedirects = 10

// NewClient returns a client for outbound requests. If allowLocal is false, connections to loopback,
// private, link-local, multicast, unspecified and the reserved addresses are refused. The check runs on the address
// the socket really connects to, so DNS names that resolve to local addresses are refused too, and
// so are redirects to such addresses.
func NewClient(allowLocal bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !allowLocal {
		dialer.Control = refuseLocal
	}
	transport := &http.Transport{
		Proxy: nil, // never send requests through environment proxies, the address check would not see the target
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return &icyConn{Conn: conn}, nil
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			return checkScheme(req.URL)
		},
	}
}

// refuseLocal is a net.Dialer Control function that rejects local addresses.
func refuseLocal(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return ErrLocalAddress
	}
	if isLocal(addr.Unmap()) {
		return ErrLocalAddress
	}
	return nil
}

// reserved are the ranges that are not public unicast addresses and that netip has no test for: they may
// reach machines of the local network or of the provider.
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),      // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),  // shared address space: carrier-grade NAT, Tailscale
	netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),  // benchmarking, used inside networks
	netip.MustParsePrefix("240.0.0.0/4"),    // reserved, with the broadcast address 255.255.255.255
	netip.MustParsePrefix("64:ff9b::/96"),   // NAT64: an IPv4 address in IPv6, possibly a local one
	netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64 for local use
	netip.MustParsePrefix("2002::/16"),      // 6to4: an IPv4 address in IPv6, possibly a local one
	netip.MustParsePrefix("2001::/32"),      // Teredo: the same
	netip.MustParsePrefix("::/96"),          // IPv4-compatible addresses, no longer used: the same
	netip.MustParsePrefix("fec0::/10"),      // site-local addresses, no longer used
}

// isLocal reports whether addr is not a public unicast address.
func isLocal(addr netip.Addr) bool {
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, p := range reserved {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// checkScheme allows only http and https URLs.
func checkScheme(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	return nil
}

// IsHTTPURL reports whether raw is an absolute http or https URL with a host.
func IsHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// Fetch sends one request to rawURL with the given extra headers and the User-Agent of the app. It returns the response without
// checking its status; the caller closes the body. Only http and https URLs are accepted.
func Fetch(ctx context.Context, client *http.Client, method, rawURL string, header http.Header) (*http.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if err := checkScheme(u); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	for k, vs := range header {
		req.Header[k] = vs
	}
	return client.Do(req)
}
