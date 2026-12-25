// Package limit bounds the outbound connections of the app: how many short fetches run at once (Fetches)
// and how many streams one radio plays (Streams).
package limit

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
)

// ErrBusy means that no fetch slot got free within the waiting time.
var ErrBusy = errors.New("too many outbound requests at the same time")

type ownerKey struct{}

type noWaitKey struct{}

// WithOwner returns a context whose fetches count for owner, e.g. a user. Fetches without an owner count
// for the whole server only.
func WithOwner(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, ownerKey{}, owner)
}

// WithoutWait returns a context whose fetches fail with ErrBusy at once if no slot is free. It is for fetches that
// may be left out.
func WithoutWait(ctx context.Context) context.Context {
	return context.WithValue(ctx, noWaitKey{}, true)
}

// Fetches bounds the fetches that run at once, per owner and in all. More fetches wait for a free slot.
type Fetches struct {
	perOwner int
	wait     time.Duration
	total    chan struct{}

	mu     sync.Mutex
	owners map[string]*ownerSlots
}

// ownerSlots are the slots of one owner. refs counts the fetches that hold or wait for one; at 0 the owner is
// dropped from the map.
type ownerSlots struct {
	slots chan struct{}
	refs  int
}

// NewFetches allows perOwner fetches of one owner and total fetches in all. A fetch waits at most wait for its
// slot, then it fails with ErrBusy.
func NewFetches(perOwner, total int, wait time.Duration) *Fetches {
	return &Fetches{
		perOwner: perOwner,
		wait:     wait,
		total:    make(chan struct{}, total),
		owners:   map[string]*ownerSlots{},
	}
}

// Client returns a copy of client whose requests each hold a slot, from before the connection until the body of
// the answer is closed. It is for answers that are read to their end; a stream would hold its slot for hours.
func (f *Fetches) Client(client *http.Client) *http.Client {
	limited := *client
	next := client.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	limited.Transport = transport{fetches: f, next: next}
	return &limited
}

// acquire takes a slot for the owner of ctx. The returned function gives it back; it may be called more than once.
func (f *Fetches) acquire(ctx context.Context) (func(), error) {
	noWait := ctx.Value(noWaitKey{}) != nil
	timer := time.NewTimer(f.wait)
	defer timer.Stop()
	take := func(slots chan struct{}) error {
		select {
		case slots <- struct{}{}:
			return nil
		default:
		}
		if noWait {
			return ErrBusy
		}
		select {
		case slots <- struct{}{}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return ErrBusy
		}
	}

	owner, _ := ctx.Value(ownerKey{}).(string)
	releaseOwner := func() {}
	if owner != "" {
		// the slot of the owner comes first, so that waiting for it does not take one from the others
		o := f.ref(owner)
		if err := take(o.slots); err != nil {
			f.unref(owner, o)
			return nil, err
		}
		releaseOwner = func() {
			<-o.slots
			f.unref(owner, o)
		}
	}
	if err := take(f.total); err != nil {
		releaseOwner()
		return nil, err
	}
	return sync.OnceFunc(func() {
		<-f.total
		releaseOwner()
	}), nil
}

func (f *Fetches) ref(owner string) *ownerSlots {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.owners[owner]
	if o == nil {
		o = &ownerSlots{slots: make(chan struct{}, f.perOwner)}
		f.owners[owner] = o
	}
	o.refs++
	return o
}

func (f *Fetches) unref(owner string, o *ownerSlots) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o.refs--
	if o.refs == 0 {
		delete(f.owners, owner)
	}
}

// transport takes a slot for each request.
type transport struct {
	fetches *Fetches
	next    http.RoundTripper
}

// RoundTrip implements http.RoundTripper.
func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	release, err := t.fetches.acquire(req.Context())
	if err != nil {
		if req.Body != nil {
			req.Body.Close() // a RoundTripper closes the body, also on errors
		}
		return nil, err
	}
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		release()
		return nil, err
	}
	resp.Body = &body{ReadCloser: resp.Body, release: release}
	return resp, nil
}

// body gives the slot back when it is closed.
type body struct {
	io.ReadCloser
	release func()
}

// Close implements io.Closer.
func (b *body) Close() error {
	defer b.release()
	return b.ReadCloser.Close()
}
