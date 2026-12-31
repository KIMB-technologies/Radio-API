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
	if n := len(c.items); n != 1 {
		t.Fatalf("entries = %d after sweep; want 1", n)
	}
	if v, ok := c.Get("c"); !ok || v != "3" {
		t.Fatalf("Get(c) = %q, %v; want \"3\", true", v, ok)
	}
}

func TestLimitedRemovesOldest(t *testing.T) {
	c := NewLimited(time.Minute, 10, func(_ string, v string) int { return len(v) })
	c.Set("a", "1234")
	c.Set("b", "1234")
	c.Set("a", "123") // set again: now the newest, and its old size does not count
	c.Set("c", "12345")
	if _, ok := c.Get("b"); ok {
		t.Error("the oldest entry is still there")
	}
	for _, key := range []string{"a", "c"} {
		if _, ok := c.Get(key); !ok {
			t.Errorf("%s was removed", key)
		}
	}
	// an entry above the maximum is not stored and pushes nothing out
	c.Set("d", "12345678901")
	if _, ok := c.Get("d"); ok || len(c.items) != 2 {
		t.Errorf("too large entry stored = %v, entries = %d; want false, 2", ok, len(c.items))
	}
	c.Clear()
	c.Set("e", "1234567890")
	if _, ok := c.Get("e"); !ok || len(c.items) != 1 {
		t.Errorf("after Clear: e found = %v, entries = %d; want true, 1", ok, len(c.items))
	}
}

func TestLimitedCountsEntries(t *testing.T) {
	c := NewLimited[int](time.Minute, 2, nil)
	for i, key := range []string{"a", "b", "c"} {
		c.Set(key, i)
	}
	if _, ok := c.Get("a"); ok || len(c.items) != 2 {
		t.Errorf("a found = %v, entries = %d; want false, 2", ok, len(c.items))
	}
}
