//go:build !minimal

package dnsserver

import (
	"log"
	"net/netip"
	"sync"
	"time"
)

// refusedLogInterval is how often refused queries are logged at most: anyone can send them.
const refusedLogInterval = time.Minute

// refusedLog logs the refused queries, so that a radio that is not allowed can be found.
type refusedLog struct {
	mu    sync.Mutex
	next  time.Time
	count int // since the last line
}

// add counts a refused query of client, and logs it if the last line is old enough.
func (r *refusedLog) add(client netip.Addr, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	now := time.Now()
	if now.Before(r.next) {
		return
	}
	hint := ""
	if client.IsPrivate() {
		hint = "; if no client has this address, Docker may hide the real one (see README, DNS server)"
	}
	log.Printf("dns: refused a query of %s: %s%s (%d refused since the last message)", client, reason, hint, r.count)
	r.count = 0
	r.next = now.Add(refusedLogInterval)
}
