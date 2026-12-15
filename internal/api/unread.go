package api

import (
	"context"
	"log"
	"sync"
	"time"
)

// unreadWindow is how long a played episode stays started. As in the legacy UnRead class, the episode
// becomes finished when no other request of the radio comes in during this time.
const unreadWindow = 2 * time.Minute

// startedEpisode is the episode a radio state played last and that is still in its window.
type startedEpisode struct {
	url   string
	until time.Time
}

// unreadTracker keeps the started episode of each radio state in memory. It is not persisted, as the
// legacy version kept it in Redis with a TTL.
type unreadTracker struct {
	mu      sync.Mutex
	started map[int]startedEpisode
}

// newUnreadTracker returns an empty tracker.
func newUnreadTracker() *unreadTracker {
	return &unreadTracker{started: make(map[int]startedEpisode)}
}

// touch is called for every request of the radio state key. A started episode other than keep is
// reverted to unread if its window is still open. The episode keep is not changed by this call.
func (s *Server) touch(ctx context.Context, key int, keep string) {
	now := s.now()
	s.unread.mu.Lock()
	st, ok := s.unread.started[key]
	if !ok || (st.url == keep && now.Before(st.until)) {
		s.unread.mu.Unlock()
		return
	}
	delete(s.unread.started, key)
	s.unread.mu.Unlock()

	if now.Before(st.until) {
		if err := s.store.SetFinished(ctx, key, st.url, false); err != nil {
			log.Printf("api: revert episode of state %d: %v", key, err)
		}
	}
}

// startEpisode is called when an episode is played. An episode that is not finished yet is marked
// finished and becomes the started episode of key, which reverts it to unread on the next request
// of the radio unless the window closes first.
func (s *Server) startEpisode(ctx context.Context, key int, episodeURL string) error {
	finished, err := s.store.IsFinished(ctx, key, episodeURL)
	if err != nil {
		return err
	}
	if finished {
		return nil
	}
	if err := s.store.SetFinished(ctx, key, episodeURL, true); err != nil {
		return err
	}
	s.unread.mu.Lock()
	s.unread.started[key] = startedEpisode{url: episodeURL, until: s.now().Add(unreadWindow)}
	s.unread.mu.Unlock()
	return nil
}

// forgetEpisode drops the started episode of key without reverting it. A manual change of the
// finished state uses this, so that the manual choice is kept.
func (s *Server) forgetEpisode(key int) {
	s.unread.mu.Lock()
	delete(s.unread.started, key)
	s.unread.mu.Unlock()
}
