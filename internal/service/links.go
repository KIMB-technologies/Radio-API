package service

import (
	"context"
	"log"
	"net/url"
	"strconv"
	"strings"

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
// server. Otherwise the episode URL is used; with resolve, a podcast with a final URL is followed to
// the address its redirects end at (the play views do this, the lists do not). A failed resolve keeps
// the stored URL.
func (s *Service) episodeLink(ctx context.Context, rd store.Radio, it store.Item, n int, episodeURL string, resolve bool) Link {
	if it.Proxy {
		return Link{RadioID: rd.ID, StreamID: StreamID{Kind: StreamEpisode, ID: it.ID, Episode: n}.String()}
	}
	if resolve && it.FinalURL {
		final, err := s.FinalURL(ctx, episodeURL)
		if err != nil {
			log.Printf("service: resolve episode %q: %v", episodeURL, err)
			return Link{URL: episodeURL}
		}
		return Link{URL: final}
	}
	return Link{URL: episodeURL}
}

// rawURLEncode is PHP rawurlencode: like url.QueryEscape, but a space is %20. It escapes the terms of
// the Radio-Browser paths as the legacy app did.
func rawURLEncode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}
