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
