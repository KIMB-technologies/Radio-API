package service

// Package playback parts keeps the listening state of podcast episodes, as the legacy UnRead class does.
// The JSON API and the radio protocol layer share one Tracker, so an episode played by a radio
// is also shown as played in the GUI and the other way round.

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/media/proxy"
)

// Window is how long a played episode stays started. A started episode is reverted to unread when the
// episode list of its podcast is shown, or when another episode of that podcast is played, within the window.
const Window = 2 * time.Minute

// startedEpisode is the episode of one podcast that a radio state played last and that is still in its window.
type startedEpisode struct {
	url   string
	until time.Time
}

// Tracker keeps the started episodes in memory, per radio state and podcast. It is not persisted, as the
// legacy version kept it in Redis with a TTL.
type Tracker struct {
	store   *store.Store
	now     func() time.Time
	mu      sync.Mutex
	started map[int]map[int]startedEpisode // radio state -> podcast item ID -> started episode
}

// PlayItem returns the station with id of the content radio of rd and the stream that plays it, and
// records the station in Recent. A Nextcloud station is recorded too, but it has no Stream: it is played
// through its own route (see NextcloudStream).
func (s *Service) PlayItem(ctx context.Context, rd store.Radio, id int) (store.Item, Stream, error) {
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return store.Item{}, Stream{}, err
	}
	it, err := s.store.GetItem(ctx, key, id)
	if err != nil {
		return store.Item{}, Stream{}, err
	}
	if it.Kind != store.KindStation {
		return store.Item{}, Stream{}, fail(ErrInvalid, "item is not a station", nil)
	}
	s.recordPlayed(ctx, key, it.ID)
	if it.Type == NextcloudType {
		return it, Stream{}, nil
	}
	return it, Stream{URL: it.URL, Proxy: it.Proxy}, nil
}

// FinalURL follows the redirects of rawURL and returns the address they end at. A failure is ErrUpstream.
func (s *Service) FinalURL(ctx context.Context, rawURL string) (string, error) {
	final, err := proxy.FinalURL(ctx, s.client, rawURL)
	if err != nil {
		return "", fail(ErrUpstream, "stream could not be resolved", fmt.Errorf("final url %q: %w", rawURL, err))
	}
	return final, nil
}

// recordPlayed remembers an own station or podcast of the content radio as played: it moves to the front of
// the last streams. A failure is logged, since playing must not fail because the list could not be stored.
func (s *Service) recordPlayed(ctx context.Context, key, itemID int) {
	if err := s.store.AddLastItemStream(ctx, key, itemID, s.now().Unix()); err != nil {
		log.Printf("service: last stream of item %d of state %d: %v", itemID, key, err)
	}
}

// NewTracker returns an empty tracker that stores the finished state in st and reads the time from now.
func NewTracker(st *store.Store, now func() time.Time) *Tracker {
	return &Tracker{store: st, now: now, started: make(map[int]map[int]startedEpisode)}
}

// Start is called when an episode of the podcast podcastID is played by the radio state key. As the legacy
// openItem does: a started episode of the same podcast with another URL is reverted to unread first, if its
// window is still open. An episode that is finished already is not started again, so the window of its
// first play counts. Any other episode becomes finished and the started episode of its podcast.
func (t *Tracker) Start(ctx context.Context, key, podcastID int, episodeURL string) error {
	now := t.now()
	t.mu.Lock()
	prev, had := t.started[key][podcastID]
	t.mu.Unlock()

	if had && prev.url != episodeURL {
		t.drop(key, podcastID)
		if now.Before(prev.until) {
			if err := t.store.SetFinished(ctx, key, prev.url, false); err != nil {
				return err
			}
		}
	}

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
	defer t.mu.Unlock()
	if t.started[key] == nil {
		t.started[key] = make(map[int]startedEpisode)
	}
	t.started[key][podcastID] = startedEpisode{url: episodeURL, until: now.Add(Window)}
	return nil
}

// Listed is called when the episode list of the podcast podcastID is shown to the radio state key. As the
// legacy searchItem does: the started episode of that podcast is reverted to unread if its window is open.
// Failures are logged, as showing the list must not fail because of the listening state.
func (t *Tracker) Listed(ctx context.Context, key, podcastID int) {
	now := t.now()
	t.mu.Lock()
	prev, had := t.started[key][podcastID]
	t.mu.Unlock()
	t.drop(key, podcastID)
	if !had || !now.Before(prev.until) {
		return
	}
	if err := t.store.SetFinished(ctx, key, prev.url, false); err != nil {
		log.Printf("playback: revert episode of state %d: %v", key, err)
	}
}

// Forget drops the started episode of the podcast podcastID without reverting it. A manual change of the
// finished state uses this, so that the manual choice is kept.
func (t *Tracker) Forget(key, podcastID int) {
	t.drop(key, podcastID)
}

// drop removes the started episode of one podcast of the state key.
func (t *Tracker) drop(key, podcastID int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if m := t.started[key]; m != nil {
		delete(m, podcastID)
		if len(m) == 0 {
			delete(t.started, key)
		}
	}
}

