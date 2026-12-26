// Package access is the network filter of ALLOWED_DOMAIN: it allows the clients whose IP is an address of an
// allowed domain, is listed itself, or is in a listed range.
package access

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	// lookupTimeout limits one DNS lookup of an allowed domain. The request that started it waits for it.
	lookupTimeout = 5 * time.Second
	// failRetry is how long a failed lookup is not tried again (at most the cache lifetime). Meanwhile the
	// addresses of the last good lookup stay allowed, so a short DNS failure does not lock the radios out, and
	// a broken domain does not cost a lookup on every request.
	failRetry = time.Minute
)

// Filter allows clients by IP, based on ALLOWED_DOMAIN ("all", or a comma-separated list of domains, IP addresses
// and IP ranges).
type Filter struct {
	all     bool
	ranges  []netip.Prefix // listed addresses and ranges, which need no lookup
	domains []string
	entries map[string]*domainIPs // by domain; the map is not changed after New
	ttl     time.Duration
	lookup  func(ctx context.Context, host string) ([]net.IP, error)
	now     func() time.Time
}

// domainIPs are the resolved addresses of one domain.
type domainIPs struct {
	mu      sync.Mutex // held during a lookup, so concurrent requests wait for one lookup
	ips     []net.IP   // of the last lookup that worked
	expires time.Time  // when to look up again
}

// New parses ALLOWED_DOMAIN. Resolved domain IPs are cached for ttl.
func New(allowed string, ttl time.Duration) (*Filter, error) {
	return newFilter(allowed, ttl, func(ctx context.Context, host string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", host)
	}, time.Now)
}

func newFilter(allowed string, ttl time.Duration, lookup func(context.Context, string) ([]net.IP, error), now func() time.Time) (*Filter, error) {
	allowed = strings.TrimSpace(allowed)
	if allowed == "all" {
		return &Filter{all: true}, nil
	}
	f := &Filter{entries: map[string]*domainIPs{}, ttl: ttl, lookup: lookup, now: now}
	for _, d := range strings.Split(allowed, ",") {
		if d = strings.TrimSpace(d); d == "" {
			continue
		}
		if looksLikeIP(d) {
			p, err := parseRange(d)
			if err != nil {
				return nil, fmt.Errorf("ALLOWED_DOMAIN: %q is not a valid IP address or range: %w", d, err)
			}
			f.ranges = append(f.ranges, p)
		} else if f.entries[d] == nil {
			f.domains = append(f.domains, d)
			f.entries[d] = &domainIPs{}
		}
	}
	if len(f.domains) == 0 && len(f.ranges) == 0 {
		return nil, errors.New(`ALLOWED_DOMAIN must be "all" or a comma-separated list of domains, IP addresses and IP ranges`)
	}
	return f, nil
}

// looksLikeIP reports whether an entry is meant as an IP address or range: it has a character that no domain
// has (":" or "/"), or only digits and dots. A mistyped address is then an error at the start, not a domain
// that never resolves.
func looksLikeIP(entry string) bool {
	return strings.ContainsAny(entry, ":/") || strings.Trim(entry, "0123456789.") == ""
}

// parseRange reads an IP address, as a range of one address, or a range in CIDR notation. Bits after the
// prefix length are ignored, so 192.0.2.7/24 is 192.0.2.0/24.
func parseRange(entry string) (netip.Prefix, error) {
	if !strings.Contains(entry, "/") {
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return netip.Prefix{}, err
		}
		if addr.Zone() != "" {
			return netip.Prefix{}, errors.New("zones are not supported")
		}
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	p, err := netip.ParsePrefix(entry)
	if err != nil {
		return netip.Prefix{}, err
	}
	if p.Addr().Is4In6() {
		// clients are compared as IPv4, so this range would never match
		return netip.Prefix{}, errors.New("write an IPv4 range as a.b.c.d/n")
	}
	return p.Masked(), nil
}

// AllowsAll reports whether ALLOWED_DOMAIN is "all".
func (f *Filter) AllowsAll() bool {
	return f.all
}

// Allowed reports whether ip is in a listed range or belongs to one of the allowed domains. The ranges are
// checked first, so their clients never wait for a DNS lookup.
func (f *Filter) Allowed(ip net.IP) bool {
	if f.all {
		return true
	}
	if ip == nil {
		return false
	}
	if addr, ok := netip.AddrFromSlice(ip); ok {
		addr = addr.Unmap() // an IPv4 client on a dual-stack listener is ::ffff:a.b.c.d
		for _, p := range f.ranges {
			if p.Contains(addr) {
				return true
			}
		}
	}
	for _, domain := range f.domains {
		for _, candidate := range f.ips(domain) {
			if candidate.Equal(ip) {
				return true
			}
		}
	}
	return false
}

// ips returns the addresses of domain, looked up again when they expired. A failed lookup keeps the addresses
// of the last good one and is tried again after failRetry.
func (f *Filter) ips(domain string) []net.IP {
	e := f.entries[domain]
	e.mu.Lock()
	defer e.mu.Unlock()
	now := f.now()
	if now.Before(e.expires) {
		return e.ips
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	resolved, err := f.lookup(ctx, domain)
	if err != nil {
		e.expires = now.Add(min(failRetry, f.ttl))
		log.Printf("access: lookup of %s failed, %d known address(es) stay allowed: %v", domain, len(e.ips), err)
		return e.ips
	}
	e.ips = resolved
	e.expires = now.Add(f.ttl)
	return e.ips
}
