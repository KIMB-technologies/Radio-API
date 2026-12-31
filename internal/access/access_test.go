package access

import (
	"context"
	"errors"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// clock is a settable time for the tests.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// newFilter is a filter with a Resolver of its own.
func newFilter(list string, ttl time.Duration, lookup func(context.Context, string) ([]net.IP, error), now func() time.Time) (*Filter, error) {
	return newResolver(ttl, lookup, now).Filter(list)
}

func newClock() *clock { return &clock{t: time.Unix(1_700_000_000, 0)} }

func TestAllowAll(t *testing.T) {
	f, err := NewResolver(time.Minute).Filter("all")
	if err != nil {
		t.Fatal(err)
	}
	if !f.Allowed(net.ParseIP("10.1.2.3")) {
		t.Fatal("all: expected access")
	}
}

func TestDomainListCachesLookups(t *testing.T) {
	calls := 0
	lookup := func(_ context.Context, host string) ([]net.IP, error) {
		calls++
		return []net.IP{net.ParseIP("192.0.2.10")}, nil
	}
	f, err := newFilter("a.example, b.example", time.Minute, lookup, newClock().now)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Allowed(net.ParseIP("192.0.2.10")) {
		t.Fatal("expected access for resolved IP")
	}
	if f.Allowed(net.ParseIP("192.0.2.99")) {
		t.Fatal("expected denial for unknown IP")
	}
	if calls != 2 {
		t.Fatalf("lookups = %d, want 2 (one per domain, then cached)", calls)
	}
}

func TestLookupErrorDenies(t *testing.T) {
	lookup := func(context.Context, string) ([]net.IP, error) {
		return nil, errors.New("no such host")
	}
	f, err := newFilter("broken.example", time.Minute, lookup, newClock().now)
	if err != nil {
		t.Fatal(err)
	}
	if f.Allowed(net.ParseIP("192.0.2.10")) {
		t.Fatal("expected denial when lookup fails")
	}
	if f.Allowed(nil) {
		t.Fatal("expected denial for no IP")
	}
}

// A failed lookup is not repeated on every request, it keeps the addresses of the last good lookup, and it is
// tried again after failRetry.
func TestFailedLookupIsCachedAndKeepsKnownAddresses(t *testing.T) {
	c := newClock()
	calls, fail := 0, false
	lookup := func(context.Context, string) ([]net.IP, error) {
		calls++
		if fail {
			return nil, errors.New("dns down")
		}
		return []net.IP{net.ParseIP("192.0.2.10")}, nil
	}
	f, err := newFilter("home.example", 20*time.Minute, lookup, c.now)
	if err != nil {
		t.Fatal(err)
	}
	ip := net.ParseIP("192.0.2.10")
	if !f.Allowed(ip) || calls != 1 {
		t.Fatalf("first request: calls %d", calls)
	}

	// the cache expires and DNS fails: the known address stays allowed, and the failure is cached
	c.t = c.t.Add(21 * time.Minute)
	fail = true
	for range 5 {
		if !f.Allowed(ip) {
			t.Fatal("a failed lookup locked out the last known address")
		}
	}
	if calls != 2 {
		t.Fatalf("lookups after the failure = %d, want 2 (one failed lookup, then cached)", calls)
	}

	// after failRetry it is tried again
	c.t = c.t.Add(failRetry)
	fail = false
	f.Allowed(ip)
	if calls != 3 {
		t.Fatalf("lookups after failRetry = %d, want 3", calls)
	}

	// the address is not kept for ever, and comes back when the lookup works again
	fail = true
	c.t = c.t.Add(maxStale - time.Minute)
	if !f.Allowed(ip) {
		t.Error("the address was dropped before maxStale")
	}
	c.t = c.t.Add(time.Minute)
	if f.Allowed(ip) {
		t.Error("the address is still allowed after maxStale")
	}
	fail = false
	c.t = c.t.Add(failRetry)
	if !f.Allowed(ip) {
		t.Error("the address is not allowed after a good lookup")
	}
}

func TestEmptyListRejected(t *testing.T) {
	if _, err := NewResolver(time.Minute).Filter(" , "); err == nil {
		t.Fatal("expected error for empty domain list")
	}
}

// Listed addresses and ranges are allowed without a DNS lookup, for IPv4 and IPv6.
func TestAddressesAndRangesNeedNoLookup(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]net.IP, error) {
		t.Errorf("unexpected lookup of %q", host)
		return nil, errors.New("no lookup expected")
	}
	f, err := newFilter("192.0.2.10, 198.51.100.77/24,2001:db8:1::5, 2001:db8:abcd::/48, ::ffff:203.0.113.4",
		time.Minute, lookup, newClock().now)
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{
		"192.0.2.10":              true,
		"::ffff:192.0.2.10":       true,
		"192.0.2.11":              false,
		"198.51.100.0":            true,
		"198.51.100.255":          true,
		"198.51.101.0":            false,
		"203.0.113.4":             true,
		"2001:db8:1::5":           true,
		"2001:db8:1::6":           false,
		"2001:db8:abcd:12:3:4::9": true,
		"2001:db8:abce::1":        false,
	} {
		if got := f.Allowed(net.ParseIP(ip)); got != want {
			t.Errorf("Allowed(%s) = %v, want %v", ip, got, want)
		}
	}
	if f.Allowed(nil) {
		t.Error("expected denial for no IP")
	}
}

// Domains and ranges can be mixed: only a client outside the ranges causes a lookup.
func TestDomainsAndRangesMixed(t *testing.T) {
	calls := 0
	lookup := func(context.Context, string) ([]net.IP, error) {
		calls++
		return []net.IP{net.ParseIP("192.0.2.10")}, nil
	}
	f, err := newFilter("home.example, 2001:db8::/32", time.Minute, lookup, newClock().now)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Allowed(net.ParseIP("2001:db8::1")) || calls != 0 {
		t.Errorf("client in the range: want access without a lookup, lookups = %d", calls)
	}
	if !f.Allowed(net.ParseIP("192.0.2.10")) || calls != 1 {
		t.Errorf("client of the domain: want access after one lookup, lookups = %d", calls)
	}
	if f.Allowed(net.ParseIP("198.51.100.1")) {
		t.Error("expected denial for another client")
	}
}

func TestInvalidAddressesRejected(t *testing.T) {
	for _, entry := range []string{"192.0.2.300", "192.0.2", "192.0.2.0/33", "192.0.2.0/", "2001:db8::/129", "2001:db8:::1",
		"[2001:db8::1]", "192.0.2.1:8080", "home.example/24", "https://home.example", "fe80::1%en0", "::ffff:192.0.2.0/120"} {
		if _, err := NewResolver(time.Minute).Filter("home.example, " + entry); err == nil {
			t.Errorf("%s: no error", entry)
		}
	}
}

// Two filters of one Resolver share the lookup of a domain, however it is written.
func TestFiltersShareLookups(t *testing.T) {
	calls := 0
	r := newResolver(time.Minute, func(context.Context, string) ([]net.IP, error) {
		calls++
		return []net.IP{net.ParseIP("192.0.2.10")}, nil
	}, newClock().now)
	for _, list := range []string{"home.example", "2001:db8::/32, Home.Example"} {
		f, err := r.Filter(list)
		if err != nil {
			t.Fatal(err)
		}
		if !f.Allowed(net.ParseIP("192.0.2.10")) || f.Allowed(net.ParseIP("192.0.2.11")) {
			t.Errorf("%s: wrong clients allowed", list)
		}
	}
	if calls != 1 {
		t.Errorf("lookups = %d, want 1", calls)
	}
}

// Domains of other filters may push a domain out of the Resolver, but a filter that is kept (ALLOWED_DOMAIN) does not
// lose its last good addresses by that.
func TestFilterKeepsForgottenDomain(t *testing.T) {
	old := maxDomains
	maxDomains = 2
	t.Cleanup(func() { maxDomains = old })

	c, fail := newClock(), false
	r := newResolver(time.Minute, func(context.Context, string) ([]net.IP, error) {
		if fail {
			return nil, errors.New("dns down")
		}
		return []net.IP{net.ParseIP("192.0.2.10")}, nil
	}, c.now)
	f, err := r.Filter("home.example")
	if err != nil {
		t.Fatal(err)
	}
	f.Allowed(net.ParseIP("192.0.2.10"))
	if _, err := r.Filter("a.example, b.example, c.example"); err != nil {
		t.Fatal(err)
	}
	if _, known := r.domains.Get("home.example"); known {
		t.Fatal("the Resolver still has the domain")
	}
	c.t, fail = c.t.Add(time.Hour), true
	if !f.Allowed(net.ParseIP("192.0.2.10")) {
		t.Error("the filter lost the last known address")
	}
}

func TestNormalize(t *testing.T) {
	for list, want := range map[string]string{
		" all ": "all",
		"ALL":   "all",
		"Home.Example,,192.0.2.7/24 , 2001:DB8::1,home.example": "home.example, 192.0.2.0/24, 2001:db8::1",
		"my_router.example.": "my_router.example.",
		"localhost":          "localhost",
	} {
		got, entries, err := Normalize(list)
		if err != nil || got != want || entries != strings.Count(want, ",")+1 {
			t.Errorf("Normalize(%q) = %q, %d, %v, want %q", list, got, entries, err, want)
		}
	}
	for _, list := range []string{"", " , ", "all, home.example", "192.0.2.300", "home example", "-home.example", "home..example",
		"müller.example", "home.example\nx", strings.Repeat("a", 64) + ".example", strings.Repeat("a.", 127) + "example"} {
		if got, _, err := Normalize(list); err == nil {
			t.Errorf("Normalize(%q) = %q, want an error", list, got)
		}
	}
}

func TestClientIP(t *testing.T) {
	for _, tc := range []struct{ remote, header, want string }{
		{"192.0.2.1:5000", "", "192.0.2.1"},
		{"[fe80::1%eth0]:5000", "", "fe80::1"},
		{"[::ffff:192.0.2.1]:5000", "", "192.0.2.1"},
		{"127.0.0.1:5000", " 198.51.100.7 ", "198.51.100.7"},
		{"127.0.0.1:5000", "unknown", "<nil>"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.remote
		if tc.header != "" {
			r.Header.Set("X-Real-IP", tc.header)
		}
		if got := ClientIP(r).String(); got != tc.want {
			t.Errorf("%s, X-Real-IP %q: %s, want %s", tc.remote, tc.header, got, tc.want)
		}
	}
}
