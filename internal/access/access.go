package access

import (
	"errors"
	"net"
	"strings"
	"time"

	"github.com/KIMB-technologies/Radio-API/internal/cache"
)

// Filter allows clients by IP, based on ALLOWED_DOMAIN ("all" or a comma-separated domain list).
type Filter struct {
	all     bool
	domains []string
	ips     *cache.Cache[[]net.IP]
	lookup  func(host string) ([]net.IP, error)
}

// New parses ALLOWED_DOMAIN. Resolved domain IPs are cached for ttl.
func New(allowed string, ttl time.Duration) (*Filter, error) {
	return newFilter(allowed, ttl, net.LookupIP)
}

func newFilter(allowed string, ttl time.Duration, lookup func(string) ([]net.IP, error)) (*Filter, error) {
	allowed = strings.TrimSpace(allowed)
	if allowed == "all" {
		return &Filter{all: true}, nil
	}

	var domains []string
	for _, d := range strings.Split(allowed, ",") {
		if d = strings.TrimSpace(d); d != "" {
			domains = append(domains, d)
		}
	}
	if len(domains) == 0 {
		return nil, errors.New(`ALLOWED_DOMAIN must be "all" or a comma-separated domain list`)
	}
	return &Filter{domains: domains, ips: cache.New[[]net.IP](ttl), lookup: lookup}, nil
}

// Allowed reports whether ip belongs to one of the allowed domains.
func (f *Filter) Allowed(ip net.IP) bool {
	if f.all {
		return true
	}

	for _, domain := range f.domains {
		ips, ok := f.ips.Get(domain)
		if !ok {
			resolved, err := f.lookup(domain)
			if err != nil {
				continue
			}
			f.ips.Set(domain, resolved)
			ips = resolved
		}
		for _, candidate := range ips {
			if candidate.Equal(ip) {
				return true
			}
		}
	}
	return false
}
