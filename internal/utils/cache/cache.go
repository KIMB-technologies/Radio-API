package cache

import (
	"sync"
	"time"
)

// Cache is an in-memory store whose entries expire after a fixed TTL.
//
// Expired entries are removed when they are read, and Set removes all expired entries at most once
// per TTL. The cache only grows through Set, so it holds at most the entries set within about two
// TTLs, without a background goroutine.
type Cache[V any] struct {
	mu        sync.Mutex
	ttl       time.Duration
	now       func() time.Time
	items     map[string]entry[V]
	nextSweep time.Time
}

type entry[V any] struct {
	value   V
	expires time.Time
}

// New creates an empty cache where every entry lives for ttl.
func New[V any](ttl time.Duration) *Cache[V] {
	return &Cache[V]{ttl: ttl, now: time.Now, items: make(map[string]entry[V])}
}

// Get returns the value for key if it is present and not expired.
func (c *Cache[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var zero V
	e, ok := c.items[key]
	if !ok {
		return zero, false
	}
	if !c.now().Before(e.expires) {
		delete(c.items, key)
		return zero, false
	}
	return e.value, true
}

// Set stores value under key for the cache TTL.
func (c *Cache[V]) Set(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	if !now.Before(c.nextSweep) {
		c.sweep(now)
		c.nextSweep = now.Add(c.ttl)
	}
	c.items[key] = entry[V]{value: value, expires: now.Add(c.ttl)}
}

// Len returns the number of stored entries, including expired ones not yet removed.
func (c *Cache[V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

// sweep removes all entries expired at now. The caller holds mu.
func (c *Cache[V]) sweep(now time.Time) {
	for key, e := range c.items {
		if !now.Before(e.expires) {
			delete(c.items, key)
		}
	}
}
