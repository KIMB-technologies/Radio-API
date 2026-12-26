//go:build !minimal

package dnsserver

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const (
	// hostCache is how long the addresses of a configured domain are kept. It is short, because a DynDNS name
	// changes.
	hostCache = time.Minute
	// hostRetry is how long a failed lookup is not tried again.
	hostRetry = 10 * time.Second
)

// hosts are the servers of one setting: fixed IP addresses, and domains that are looked up in the upstream.
type hosts struct {
	addrs   []netip.Addr
	domains []*domain
}

// domain keeps the addresses of a domain.
type domain struct {
	name     string
	upstream *upstream
	v4, v6   records
}

// records are the addresses of one type.
type records struct {
	mu      sync.Mutex // held during a lookup, so concurrent queries wait for one lookup
	addrs   []netip.Addr
	err     error // of the last lookup, if none has worked yet
	known   bool  // a lookup has worked
	expires time.Time
}

// parseHosts reads a comma-separated list of domains, IPv4 and IPv6 addresses.
func parseHosts(value string, up *upstream) (*hosts, error) {
	h := &hosts{}
	for _, entry := range strings.Split(value, ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		if strings.Contains(entry, ":") || strings.Trim(entry, "0123456789.") == "" {
			addr, err := netip.ParseAddr(entry)
			if err != nil || addr.Zone() != "" || addr.IsUnspecified() {
				return nil, fmt.Errorf("%q is not an IP address (write it without a port)", entry)
			}
			if addr = addr.Unmap(); !slices.Contains(h.addrs, addr) {
				h.addrs = append(h.addrs, addr)
			}
			continue
		}
		if !isDomain(entry) {
			return nil, fmt.Errorf("%q is not a domain or IP address", entry)
		}
		if _, ok := radioDomain(dns.Fqdn(entry)); ok {
			return nil, fmt.Errorf("%q is a domain of the radios, which this server answers itself", entry)
		}
		h.domains = append(h.domains, &domain{name: dns.Fqdn(entry), upstream: up})
	}
	if len(h.addrs) == 0 && len(h.domains) == 0 {
		return nil, errors.New("a domain or IP address is required")
	}
	return h, nil
}

// isDomain reports whether s has only the characters of a host name, so that a URL is an error at the start.
func isDomain(s string) bool {
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_.", c)) {
			return false
		}
	}
	_, ok := dns.IsDomainName(s)
	return ok
}

// lookup returns the IPv4 (type A) or IPv6 (AAAA) addresses of all entries. It fails only if there is no address
// because of a failed lookup.
func (h *hosts) lookup(ctx context.Context, qtype uint16) ([]netip.Addr, error) {
	var found []netip.Addr
	for _, addr := range h.addrs {
		if addr.Is4() == (qtype == dns.TypeA) { // "ipv4 == (ipv4 query)" OR "!ipv4 == !(ipv4 query)"
			found = append(found, addr)
		}
	}
	var failed error
	for _, d := range h.domains {
		addrs, err := d.lookup(ctx, qtype)
		if err != nil {
			failed = err
		}
		for _, addr := range addrs {
			if !slices.Contains(found, addr) {
				found = append(found, addr)
			}
		}
	}
	if len(found) == 0 {
		return nil, failed
	}
	return found, nil
}

// lookup returns the addresses of the domain, looked up again when they expired. A failed lookup keeps the last
// known addresses, so the radios go on when the upstream has a problem.
func (d *domain) lookup(ctx context.Context, qtype uint16) ([]netip.Addr, error) {
	r := &d.v4
	if qtype == dns.TypeAAAA {
		r = &d.v6
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Now().Before(r.expires) {
		return r.addrs, r.err
	}
	// Not the time left of this query: it may have waited for the lock, and its timeout would then count as a
	// failed lookup for all.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queryTimeout)
	defer cancel()
	addrs, err := d.upstream.lookup(ctx, d.name, qtype)
	switch {
	case err == nil:
		r.addrs, r.err, r.known = addrs, nil, true
		r.expires = time.Now().Add(hostCache)
	case r.known:
		r.expires = time.Now().Add(hostRetry)
	default:
		r.err = err
		r.expires = time.Now().Add(hostRetry)
	}
	return r.addrs, r.err
}
