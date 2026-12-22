package access

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// clock is a settable time for the tests.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newClock() *clock { return &clock{t: time.Unix(1_700_000_000, 0)} }

func TestAllowAll(t *testing.T) {
	f, err := New("all", time.Minute)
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
}

func TestEmptyListRejected(t *testing.T) {
	if _, err := New(" , ", time.Minute); err == nil {
		t.Fatal("expected error for empty domain list")
	}
}
