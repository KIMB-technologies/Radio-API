// Package access holds the network filters: ALLOWED_DOMAIN for the whole server, and the allowed networks of a single
// radio. Both are lists of domains, IP addresses and IP ranges. A filter allows the clients whose IP is an address of
// a listed domain, is listed itself, or is in a listed range. All filters share the resolved domains (Resolver).
package access

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/cache"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
)

const (
	// lookupTimeout limits one DNS lookup of an allowed domain. The request that started it waits for it.
	lookupTimeout = 5 * time.Second
	// failRetry is how long a failed lookup is not tried again (at most the cache lifetime). Meanwhile the
	// addresses of the last good lookup stay allowed, so a short DNS failure does not lock the radios out, and
	// a broken domain does not cost a lookup on every request.
	failRetry = time.Minute
	// maxStale is how old the last good lookup may be for its addresses to stay allowed: the address of a domain
	// that is gone may belong to someone else by then.
	maxStale = 24 * time.Hour
	// keepDomain is how long the Resolver remembers a domain after its last good lookup. The addresses are looked up
	// again much earlier (the ttl of the Resolver); this only drops the domains that no radio lists any more.
	keepDomain = 24 * time.Hour
	// allowAll is the list that allows every client.
	allowAll = "all"
)

// maxDomains is how many domains the Resolver remembers, since users can list any domain for their radios.
var maxDomains = limit.Server(10000)

// Resolver looks up the domains of the filters and keeps their addresses, so filters with the same domain share one
// lookup. The app has one Resolver. It is safe for concurrent use.
type Resolver struct {
	ttl    time.Duration
	lookup func(ctx context.Context, host string) ([]net.IP, error)
	now    func() time.Time

	mu      sync.Mutex // held while a domain is looked for and added, so it is added once
	domains *cache.Cache[*domainIPs]
}

// domainIPs are the resolved addresses of one domain.
type domainIPs struct {
	name    string
	mu      sync.Mutex // held during a lookup, so concurrent requests wait for one lookup
	ips     []net.IP   // of the last lookup that worked
	good    time.Time  // when that was
	expires time.Time  // when to look up again
}

// NewResolver returns a Resolver that uses the addresses of a domain for ttl.
func NewResolver(ttl time.Duration) *Resolver {
	return newResolver(ttl, func(ctx context.Context, host string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", host)
	}, time.Now)
}

func newResolver(ttl time.Duration, lookup func(context.Context, string) ([]net.IP, error), now func() time.Time) *Resolver {
	return &Resolver{ttl: ttl, lookup: lookup, now: now, domains: cache.NewLimited[*domainIPs](max(keepDomain, ttl), maxDomains, nil)}
}

// domain returns the entry of a domain, a new one without addresses if it is not known yet.
func (r *Resolver) domain(name string) *domainIPs {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.domains.Get(name)
	if !ok {
		d = &domainIPs{name: name}
		r.domains.Set(name, d)
	}
	return d
}

// Filter allows clients by IP, based on a list ("all", or a comma-separated list of domains, IP addresses and IP
// ranges).
type Filter struct {
	all      bool
	ranges   []netip.Prefix // listed addresses and ranges, which need no lookup
	domains  []*domainIPs   // kept here too, so a filter does not lose the ones the Resolver forgets
	resolver *Resolver
}

// Filter parses a list. It makes no lookup, so a filter for a single request is cheap.
func (r *Resolver) Filter(list string) (*Filter, error) {
	if strings.TrimSpace(list) == allowAll {
		return &Filter{all: true}, nil
	}
	entries, err := parse(list)
	if err != nil {
		return nil, err
	}
	f := &Filter{resolver: r}
	for _, e := range entries {
		if e.domain != "" {
			f.domains = append(f.domains, r.domain(e.domain))
		} else {
			f.ranges = append(f.ranges, e.ips)
		}
	}
	return f, nil
}

// entry is one entry of a list: a domain, or a range (of one address for a listed address).
type entry struct {
	domain string
	ips    netip.Prefix
}

func (e entry) String() string {
	switch {
	case e.domain != "":
		return e.domain
	case e.ips.IsSingleIP():
		return e.ips.Addr().String()
	default:
		return e.ips.String()
	}
}

// parse reads the entries of a list that is not "all". Empty and repeated entries are left out.
func parse(list string) ([]entry, error) {
	var entries []entry
	for _, text := range strings.Split(list, ",") {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		var e entry
		if looksLikeIP(text) {
			p, err := parseRange(text)
			if err != nil {
				return nil, fmt.Errorf("%q is not a valid IP address or range: %w", text, err)
			}
			e.ips = p
		} else {
			e.domain = strings.ToLower(text)
		}
		if !slices.Contains(entries, e) {
			entries = append(entries, e)
		}
	}
	if len(entries) == 0 {
		return nil, errors.New(`must be "all" or a comma-separated list of domains, IP addresses and IP ranges`)
	}
	return entries, nil
}

// domainPattern is the form of a domain: labels of letters, digits, - and _, with dots between them.
var domainPattern = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)*[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.?$`)

// maxDomainLength is the length of the longest domain in DNS, as text.
const maxDomainLength = 253

// Normalize checks a list that a user entered and returns it in one form ("a.example, 192.0.2.0/24") with the number
// of its entries. It is stricter than Filter: a domain that cannot exist is an error, since nobody would see in the
// log that it never resolves.
func Normalize(list string) (normalized string, entries int, err error) {
	if strings.EqualFold(strings.TrimSpace(list), allowAll) {
		return allowAll, 1, nil
	}
	parsed, err := parse(list)
	if err != nil {
		return "", 0, err
	}
	texts := make([]string, len(parsed))
	for i, e := range parsed {
		if e.domain == allowAll {
			return "", 0, errors.New(`"all" cannot be combined with other entries`)
		}
		if e.domain != "" && (len(e.domain) > maxDomainLength || !domainPattern.MatchString(e.domain)) {
			return "", 0, fmt.Errorf("%q is not a valid domain", e.domain)
		}
		texts[i] = e.String()
	}
	return strings.Join(texts, ", "), len(texts), nil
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

// AllowsAll reports whether the list is "all".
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
		for _, candidate := range f.resolver.ips(domain) {
			if candidate.Equal(ip) {
				return true
			}
		}
	}
	return false
}

// ips returns the addresses of a domain, looked up again when they expired. A failed lookup keeps the addresses
// of the last good one for maxStale, and is tried again after failRetry.
func (r *Resolver) ips(d *domainIPs) []net.IP {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := r.now()
	if now.Before(d.expires) {
		return d.ips
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	resolved, err := r.lookup(ctx, d.name)
	if err != nil {
		d.expires = now.Add(min(failRetry, r.ttl))
		if now.Sub(d.good) >= maxStale {
			d.ips = nil
		}
		log.Printf("access: lookup of %s failed, %d known address(es) stay allowed: %v", d.name, len(d.ips), err)
		return d.ips
	}
	d.ips, d.good = resolved, now
	d.expires = now.Add(r.ttl)
	r.domains.Set(d.name, d) // remembered for keepDomain from now on
	return d.ips
}
