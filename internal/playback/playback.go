// Package playback keeps the listening state of podcast episodes, as the legacy UnRead class does.
// The JSON API and the radio protocol layer share one Tracker, so an episode played by a radio
// is also shown as played in the GUI and the other way round.
package playback

import (
	"context"
	"log"
	"sync"
	"time"

	"kimb-technologies.eu/radio-api/internal/store"
)

// Window is how long a played episode stays started. As in the legacy UnRead class, the episode
// becomes finished when no other request of the radio comes in during this time.
const Window = 2 * time.Minute

// startedEpisode is the episode a radio state played last and that is still in its window.
type startedEpisode struct {
	url   string
	until time.Time
}

// Tracker keeps the started episode of each radio state in memory. It is not persisted, as the
// legacy version kept it in Redis with a TTL.
type Tracker struct {
	store   *store.Store
	now     func() time.Time
	mu      sync.Mutex
	started map[int]startedEpisode
}

// NewTracker returns an empty tracker that stores the finished state in st and reads the time from now.
func NewTracker(st *store.Store, now func() time.Time) *Tracker {
	return &Tracker{store: st, now: now, started: make(map[int]startedEpisode)}
}

// Touch is called for every request of the radio state key. A started episode other than keep is
// reverted to unread if its window is still open. The episode keep is not changed by this call.
func (t *Tracker) Touch(ctx context.Context, key int, keep string) {
	now := t.now()
	t.mu.Lock()
	st, ok := t.started[key]
	if !ok || (st.url == keep && now.Before(st.until)) {
		t.mu.Unlock()
		return
	}
	delete(t.started, key)
	t.mu.Unlock()

	if now.Before(st.until) {
		if err := t.store.SetFinished(ctx, key, st.url, false); err != nil {
			log.Printf("playback: revert episode of state %d: %v", key, err)
		}
	}
}

// Start is called when an episode is played. An episode that is not finished yet is marked
// finished and becomes the started episode of key, which reverts it to unread on the next request
// of the radio unless the window closes first.
func (t *Tracker) Start(ctx context.Context, key int, episodeURL string) error {
	finished, err := t.store.IsFinished(ctx, key, episodeURL)
	if err != nil {
		return err
	}
	if finished {
		return nil
	}
	if err := t.store.SetFinished(ctx, key, episodeURL, true); err != nil {
		return err
	}
	t.mu.Lock()
	t.started[key] = startedEpisode{url: episodeURL, until: t.now().Add(Window)}
	t.mu.Unlock()
	return nil
}

// Forget drops the started episode of key without reverting it. A manual change of the
// finished state uses this, so that the manual choice is kept.
func (t *Tracker) Forget(key int) {
	t.mu.Lock()
	delete(t.started, key)
	t.mu.Unlock()
}
