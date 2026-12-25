package images

import (
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

const (
	// maxConverting is how many conversions run at the same time; others wait. With maxPixels it bounds the
	// memory that logos take, whatever number of radios asks at once.
	maxConverting = 5
	// convertWait is how long a request waits for its conversion, with the wait for a place.
	convertWait = 10 * time.Second
	// stuckAfter is the age from which a conversion counts as stuck. One takes far less than a second usually.
	stuckAfter = 5 * time.Minute
)

// errNotConverted means that a conversion did not end within convertWait, or could not start. It says nothing
// about the logo.
var errNotConverted = errors.New("the conversion takes too long")

// conversions runs the conversions of logos in a limited number of places. A conversion cannot be stopped from
// outside, since the decoders take no context: a request stops waiting for it, but it keeps its place until it
// ends, so that stuck ones never take more than maxConverting CPUs.
type conversions struct {
	places chan struct{}
	wait   time.Duration
	now    func() time.Time

	mu      sync.Mutex
	running map[string]time.Time // logo URL -> start of its conversion
}

func newConversions() *conversions {
	return &conversions{
		places:  make(chan struct{}, maxConverting),
		wait:    convertWait,
		now:     time.Now,
		running: map[string]time.Time{},
	}
}

// run calls convert for the logo at url when a place is free, and returns its error. After the waiting time it
// returns errNotConverted; a convert that has started goes on in the background then.
func (c *conversions) run(url string, convert func() error) error {
	timer := time.NewTimer(c.wait)
	defer timer.Stop()
	select {
	case c.places <- struct{}{}:
	case <-timer.C:
		return errNotConverted
	}
	c.mu.Lock()
	c.running[url] = c.now()
	c.mu.Unlock()

	done := make(chan error, 1) // buffered: nobody may be waiting any more
	go func() {
		warn := time.AfterFunc(stuckAfter, func() {
			log.Printf("images: the conversion of logo %s runs for more than %s; it only ends with a restart if it is stuck", url, stuckAfter)
		})
		err := convert()
		warn.Stop()
		c.mu.Lock()
		delete(c.running, url)
		c.mu.Unlock()
		<-c.places
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		return errNotConverted
	}
}

// isRunning reports whether the logo at url is being converted.
func (c *conversions) isRunning(url string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.running[url]
	return ok
}

// check returns an error if every place is taken by a stuck conversion, so that no new logo can be converted.
// Places that are only busy are fine.
func (c *conversions) check() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.running) < maxConverting {
		return nil
	}
	now := c.now()
	for _, start := range c.running {
		if now.Sub(start) < stuckAfter {
			return nil
		}
	}
	return fmt.Errorf("all %d conversions run for more than %s; new logos need a restart", maxConverting, stuckAfter)
}
