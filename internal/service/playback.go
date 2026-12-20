package service

import (
	"context"
	"fmt"
	"log"

	"kimb-technologies.eu/radio-api/internal/proxy"
	"kimb-technologies.eu/radio-api/internal/store"
)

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
