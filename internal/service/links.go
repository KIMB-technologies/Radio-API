package service

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"strings"

	"kimb-technologies.eu/radio-api/internal/store"
)

// radioParam is the identity parameter of the stream links of rd. An old radio gets mac, as the legacy
// app sent it. A JSON radio has no MAC and sends no Authorization header to audio streams, so its links
// carry rid. A radio without either gets nothing.
func radioParam(rd store.Radio) string {
	switch {
	case rd.MAC != nil:
		return "&mac=" + *rd.MAC
	case rd.RID != nil:
		return "&rid=" + *rd.RID
	}
	return ""
}

// stationLink is the link of a station of the content radio: stream.php for a proxied station, else the
// URL of the station.
func stationLink(rd store.Radio, it store.Item) Link {
	if it.Proxy {
		return Link{Local: fmt.Sprintf("stream.php?id=%d%s", it.ID, radioParam(rd))}
	}
	return Link{URL: it.URL}
}

// episodeLink is the link of episode n of the podcast it (with ID pid). A proxied podcast goes through
// stream.php. Otherwise the episode URL is used; with resolve, a podcast with a final URL is followed to
// the address its redirects end at (the play views do this, the lists do not). A failed resolve keeps
// the stored URL.
func (s *Service) episodeLink(ctx context.Context, rd store.Radio, it store.Item, n int, episodeURL string, resolve bool) Link {
	if it.Proxy {
		return Link{Local: fmt.Sprintf("stream.php?id=%d&eid=%d%s", it.ID, n, radioParam(rd))}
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
