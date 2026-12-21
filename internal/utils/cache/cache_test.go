package cache

import (
	"testing"
	"time"
)

func TestEntryExpires(t *testing.T) {
	now := time.Unix(0, 0)
	c := New[string](time.Minute)
	c.now = func() time.Time { return now }

	c.Set("a", "1")
	if v, ok := c.Get("a"); !ok || v != "1" {
		t.Fatalf("Get(a) = %q, %v; want \"1\", true", v, ok)
	}

	now = now.Add(time.Minute)
	if _, ok := c.Get("a"); ok {
		t.Fatal("Get(a) found an expired entry")
	}
}

func TestSetSweepsExpiredEntries(t *testing.T) {
	now := time.Unix(0, 0)
	c := New[string](time.Minute)
	c.now = func() time.Time { return now }

	c.Set("a", "1")
	c.Set("b", "2")
	now = now.Add(time.Minute)
	// a and b are never read again; the next Set after one TTL must remove them
	c.Set("c", "3")
	if n := c.Len(); n != 1 {
		t.Fatalf("Len() = %d after sweep; want 1", n)
	}
	if v, ok := c.Get("c"); !ok || v != "3" {
		t.Fatalf("Get(c) = %q, %v; want \"3\", true", v, ok)
	}
}
