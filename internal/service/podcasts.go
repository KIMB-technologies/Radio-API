package service

import (
	"context"
	"log"

	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// Podcast is a podcast item with its loaded feed.
type Podcast struct {
	Item store.Item
	Feed podcast.Feed
}

// Logo returns the outside logo of the podcast: that of its feed, or the one the user entered if the feed has none
// that can be shown.
func (p Podcast) Logo() string {
	if outbound.IsHTTPURL(p.Feed.Logo) {
		return p.Feed.Logo
	}
	return p.Item.Logo
}

// Playing is an episode that is started.
type Playing struct {
	Podcast Podcast
	Number  int // 1-based episode number, as the radios and the JSON API number them
	Episode podcast.Episode
}

// episodeAt returns the episode with the 1-based number n of feed.
func episodeAt(feed podcast.Feed, n int) (podcast.Episode, bool) {
	if n < 1 || n > len(feed.Episodes) {
		return podcast.Episode{}, false
	}
	return feed.Episodes[n-1], true
}

// Podcast returns the podcast with id of the content radio of rd, with its feed loaded, as the episode
// list of the radio shows it: a started episode of this podcast is reverted to unread (see
// service.Tracker.Listed). A station is ErrInvalid; a feed that cannot be loaded is ErrUpstream.
func (s *Service) Podcast(ctx context.Context, rd store.Radio, id int) (Podcast, error) {
	ctx = forRadio(ctx, rd)
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return Podcast{}, err
	}
	s.tracker.Listed(ctx, key, id)
	return s.podcast(ctx, key, id)
}

// podcast loads the podcast with id of the state radio key, without touching the listening state.
func (s *Service) podcast(ctx context.Context, key, id int) (Podcast, error) {
	it, err := s.store.GetItem(ctx, key, id)
	if err != nil {
		return Podcast{}, err
	}
	if it.Kind != store.KindPodcast {
		return Podcast{}, fail(ErrInvalid, "item is not a podcast", nil)
	}
	kind := podcast.KindFeed
	if it.Type == NextcloudType {
		kind = podcast.KindNextcloud
	}
	feed, err := s.podcasts.Load(ctx, it.URL, kind)
	if err != nil {
		return Podcast{}, fail(ErrUpstream, "podcast could not be loaded", err)
	}
	return Podcast{Item: it, Feed: feed}, nil
}

// Finished returns the episode URLs the content radio of rd has finished.
func (s *Service) Finished(ctx context.Context, rd store.Radio) (map[string]bool, error) {
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return nil, err
	}
	return s.store.FinishedURLs(ctx, key)
}

// PlayEpisode starts the episode n of the podcast id of rd and returns it. The episode becomes
// the started one of its podcast in the listening state (see service.Tracker.Start).
func (s *Service) PlayEpisode(ctx context.Context, rd store.Radio, id, n int) (Playing, error) {
	ctx = forRadio(ctx, rd)
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return Playing{}, err
	}
	p, err := s.podcast(ctx, key, id)
	if err != nil {
		return Playing{}, err
	}
	ep, ok := episodeAt(p.Feed, n)
	if !ok {
		return Playing{}, ErrNotFound
	}
	s.recordPlayed(ctx, key, id)
	if err := s.tracker.Start(ctx, key, id, ep.URL); err != nil {
		// playing must not fail because the state could not be stored
		log.Printf("service: start episode %q of state %d: %v", ep.URL, key, err)
	}
	return Playing{
		Podcast: p,
		Number:  n,
		Episode: ep,
	}, nil
}

// SetFinished marks the episode n of the podcast id of rd as finished or unread. A manual change keeps
// its state: the started episode is forgotten, not reverted.
func (s *Service) SetFinished(ctx context.Context, rd store.Radio, id, n int, finished bool) error {
	ctx = forRadio(ctx, rd)
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return err
	}
	ep, err := s.episode(ctx, key, id, n)
	if err != nil {
		return err
	}
	if err := s.store.SetFinished(ctx, key, ep.URL, finished); err != nil {
		return err
	}
	s.tracker.Forget(key, id)
	return nil
}

// episode returns the episode n of the podcast id of the state radio key.
func (s *Service) episode(ctx context.Context, key, id, n int) (podcast.Episode, error) {
	p, err := s.podcast(ctx, key, id)
	if err != nil {
		return podcast.Episode{}, err
	}
	ep, ok := episodeAt(p.Feed, n)
	if !ok {
		return podcast.Episode{}, ErrNotFound
	}
	return ep, nil
}
