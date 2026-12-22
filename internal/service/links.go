package service

import (
	"context"
	"log"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/store"
)

// stationLink is the link of a station of the content radio: the Nextcloud route for a Nextcloud station
// (its proxy flag is ignored), a stream of this server for a proxied station, else the URL of the station.
// The stream belongs to rd, the radio the link is for.
func stationLink(rd store.Radio, it store.Item) Link {
	if it.Type == NextcloudType {
		return Link{RadioID: rd.ID, StreamID: strconv.Itoa(it.ID), Nextcloud: true}
	}
	if it.Proxy {
		return Link{RadioID: rd.ID, StreamID: strconv.Itoa(it.ID)}
	}
	return Link{URL: it.URL}
}

// episodeLink is the link of episode n of the podcast it. A proxied podcast goes through a stream of this
// server. Otherwise the episode URL is used; with resolve, it is the address of episodeURL (the play views
// resolve, the lists do not).
func (s *Service) episodeLink(ctx context.Context, rd store.Radio, it store.Item, n int, episodeURL string, resolve bool) Link {
	if it.Proxy {
		return Link{RadioID: rd.ID, StreamID: StreamID{Kind: StreamEpisode, ID: it.ID, Episode: n}.String()}
	}
	if resolve {
		return Link{URL: s.episodeURL(ctx, it, episodeURL)}
	}
	return Link{URL: episodeURL}
}

// episodeURL is the address an episode of the podcast it plays from, when it is not proxied: with final_url,
// the address the redirects of episodeURL end at, else episodeURL. A failed resolve keeps episodeURL.
func (s *Service) episodeURL(ctx context.Context, it store.Item, episodeURL string) string {
	if !it.FinalURL {
		return episodeURL
	}
	final, err := s.FinalURL(ctx, episodeURL)
	if err != nil {
		log.Printf("service: resolve episode %q of podcast %d: %s", episodeURL, it.ID, LogText(err))
		return episodeURL
	}
	return final
}
