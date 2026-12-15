package access

import (
	"errors"
	"net"
	"testing"
	"time"
)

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
	lookup := func(host string) ([]net.IP, error) {
		calls++
		return []net.IP{net.ParseIP("192.0.2.10")}, nil
	}
	f, err := newFilter("a.example, b.example", time.Minute, lookup)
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
	lookup := func(host string) ([]net.IP, error) {
		return nil, errors.New("no such host")
	}
	f, err := newFilter("broken.example", time.Minute, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if f.Allowed(net.ParseIP("192.0.2.10")) {
		t.Fatal("expected denial when lookup fails")
	}
}

func TestEmptyListRejected(t *testing.T) {
	if _, err := New(" , ", time.Minute); err == nil {
		t.Fatal("expected error for empty domain list")
	}
}
