package cache

import (
	"container/list"
	"sync"
	"time"
)

// Cache is an in-memory store whose entries expire after a fixed TTL.
//
// Expired entries are removed when they are read, and every Set removes all expired entries. There is no
// background goroutine, so expired entries stay in memory while the cache is not used. A cache made with
// NewLimited also has a maximum size: Set then removes the oldest entries above it.
type Cache[V any] struct {
	mu    sync.Mutex
	ttl   time.Duration
	now   func() time.Time
	items map[string]*list.Element // of *entry[V]
	order *list.List               // oldest first; all entries have the same TTL, so this is also the order they expire in

	max    int // the largest total size, 0 for no limit
	sizeOf func(key string, value V) int
	size   int // the size of all entries
}

type entry[V any] struct {
	key     string
	value   V
	size    int
	expires time.Time
}

// New creates an empty cache where every entry lives for ttl.
func New[V any](ttl time.Duration) *Cache[V] {
	return &Cache[V]{ttl: ttl, now: time.Now, items: make(map[string]*list.Element), order: list.New()}
}

// NewLimited creates a cache like New whose entries have a total size of at most max. sizeOf gives the size of
// one entry, in any unit; nil counts the entries. An entry that is larger than max is not stored.
func NewLimited[V any](ttl time.Duration, max int, sizeOf func(key string, value V) int) *Cache[V] {
	c := New[V](ttl)
	c.max = max
	c.sizeOf = sizeOf
	if sizeOf == nil {
		c.sizeOf = func(string, V) int { return 1 }
	}
	return c
}

// Get returns the value for key if it is present and not expired.
func (c *Cache[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var zero V
	el, ok := c.items[key]
	if !ok {
		return zero, false
	}
	e := el.Value.(*entry[V])
	if !c.now().Before(e.expires) {
		c.remove(el)
		return zero, false
	}
	return e.value, true
}

// Set stores value under key for the cache TTL.
func (c *Cache[V]) Set(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	if old, ok := c.items[key]; ok {
		c.remove(old)
	}
	size := 0
	if c.max > 0 {
		size = c.sizeOf(key, value)
	}
	for el := c.order.Front(); el != nil; el = c.order.Front() {
		expired := !now.Before(el.Value.(*entry[V]).expires)
		full := c.max > 0 && size <= c.max && c.size+size > c.max
		if !expired && !full {
			break
		}
		c.remove(el)
	}
	if c.max > 0 && size > c.max {
		return
	}
	c.items[key] = c.order.PushBack(&entry[V]{key: key, value: value, size: size, expires: now.Add(c.ttl)})
	c.size += size
}

// Len returns the number of stored entries, including expired ones not yet removed.
func (c *Cache[V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

// Clear removes all entries.
func (c *Cache[V]) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.items)
	c.order.Init()
	c.size = 0
}

// remove drops one entry. The caller holds mu.
func (c *Cache[V]) remove(el *list.Element) {
	e := c.order.Remove(el).(*entry[V])
	delete(c.items, e.key)
	c.size -= e.size
}
