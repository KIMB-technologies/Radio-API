// Package access is the network filter of ALLOWED_DOMAIN: it allows the clients whose IP is an address of an
// allowed domain.
package access

import (
	"context"
	"errors"
	"log"
	"net"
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

// Filter allows clients by IP, based on ALLOWED_DOMAIN ("all" or a comma-separated domain list).
type Filter struct {
	all     bool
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
		if d = strings.TrimSpace(d); d != "" && f.entries[d] == nil {
			f.domains = append(f.domains, d)
			f.entries[d] = &domainIPs{}
		}
	}
	if len(f.domains) == 0 {
		return nil, errors.New(`ALLOWED_DOMAIN must be "all" or a comma-separated domain list`)
	}
	return f, nil
}

// Allowed reports whether ip belongs to one of the allowed domains.
func (f *Filter) Allowed(ip net.IP) bool {
	if f.all {
		return true
	}
	if ip == nil {
		return false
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
