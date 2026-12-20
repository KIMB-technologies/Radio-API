package service

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/store"
)

// StreamKind is the kind of item a stream route plays.
type StreamKind int

const (
	// StreamStation is a station of the database (ID from 1000).
	StreamStation StreamKind = iota + 1
	// StreamEpisode is an episode of a podcast of the database.
	StreamEpisode
	// StreamBrowser is a Radio-Browser station (its 32 hex digit UUID).
	StreamBrowser
	// StreamOwn is an own stream of the server (ID 1 to 999, see own_streams.go).
	StreamOwn
)

// firstStationID is the lowest ID of a station or podcast of the database. The IDs below it are own streams.
const firstStationID = 1000

// StreamID names the item of a stream route: "1001" (a station or podcast ID), "5" (own stream 5), "1001X2"
// (episode 2 of podcast 1001) or the 32 hex digits of a Radio-Browser station.
type StreamID struct {
	Kind    StreamKind
	ID      int    // station ID, or podcast ID of an episode
	Episode int    // episode number, episodes only
	UUID    string // Radio-Browser station, browser only
}

var (
	streamNumber  = regexp.MustCompile(`^[0-9]+$`)
	streamEpisode = regexp.MustCompile(`^([0-9]+)X([0-9]+)$`)
	streamUUID    = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// ParseStreamID reads the item of a stream route. Leading zeros are accepted, as the legacy app did. A
// text of another form is ErrInvalid.
func ParseStreamID(text string) (StreamID, error) {
	switch {
	case streamNumber.MatchString(text):
		id, err := strconv.Atoi(text)
		if err != nil {
			return StreamID{}, fail(ErrInvalid, "invalid stream id", err)
		}
		if id < firstStationID {
			return StreamID{Kind: StreamOwn, ID: id}, nil
		}
		return StreamID{Kind: StreamStation, ID: id}, nil
	case streamEpisode.MatchString(text):
		m := streamEpisode.FindStringSubmatch(text)
		id, errID := strconv.Atoi(m[1])
		n, errN := strconv.Atoi(m[2])
		if errID != nil || errN != nil {
			return StreamID{}, fail(ErrInvalid, "invalid episode id", nil)
		}
		return StreamID{Kind: StreamEpisode, ID: id, Episode: n}, nil
	case streamUUID.MatchString(text):
		return StreamID{Kind: StreamBrowser, UUID: text}, nil
	}
	return StreamID{}, fail(ErrInvalid, "invalid stream id", nil)
}

// String is the form of the stream ID in a path: the inverse of ParseStreamID.
func (id StreamID) String() string {
	switch id.Kind {
	case StreamEpisode:
		return fmt.Sprintf("%dX%d", id.ID, id.Episode)
	case StreamBrowser:
		return id.UUID
	}
	return strconv.Itoa(id.ID)
}

// StreamOf returns the stream that the stream route of rd plays for the item id. The decision follows the
// item: a proxied item is streamed by the server, an episode with a final URL is followed to the address
// its redirects end at, and any other item is sent to its URL. Fetching a stream changes nothing: the
// listening state, Recent and the Radio-Browser clicks are left alone.
//
// Errors: ErrNotFound for an unknown item, ErrInvalid for an item of another kind, ErrOtherRoute for a
// Nextcloud station (it is played through its own route, see NextcloudStream), ErrUpstream when a podcast
// feed cannot be loaded.
func (s *Service) StreamOf(ctx context.Context, rd store.Radio, id StreamID) (playback.Stream, error) {
	if id.Kind == StreamBrowser {
		return s.browserStream(ctx, id.UUID)
	}
	if id.Kind == StreamOwn {
		return s.ownStreamOf(ctx, id.ID)
	}
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return playback.Stream{}, err
	}
	if id.Kind == StreamStation {
		it, err := s.store.GetItem(ctx, key, id.ID)
		if err != nil {
			return playback.Stream{}, err
		}
		if it.Kind != store.KindStation {
			return playback.Stream{}, fail(ErrInvalid, "item is not a station", nil)
		}
		if it.Type == NextcloudType {
			return playback.Stream{}, ErrOtherRoute
		}
		return playback.Stream{URL: it.URL, Proxy: it.Proxy}, nil
	}

	pod, err := s.podcast(ctx, key, id.ID)
	if err != nil {
		return playback.Stream{}, err
	}
	ep, ok := EpisodeAt(pod.Feed, id.Episode)
	if !ok {
		return playback.Stream{}, ErrNotFound
	}
	switch {
	case pod.Item.Proxy:
		return playback.Stream{URL: ep.URL, Proxy: true}, nil
	case pod.Item.FinalURL:
		// as the episode view does: an address that cannot be resolved keeps the stored URL
		final, err := s.FinalURL(ctx, ep.URL)
		if err != nil {
			log.Printf("service: stream of episode %d of %d: %v", id.Episode, id.ID, err)
			return playback.Stream{URL: ep.URL}, nil
		}
		return playback.Stream{URL: final}, nil
	}
	return playback.Stream{URL: ep.URL}, nil
}

// browserStream returns the URL of the Radio-Browser station with the UUID uuid. Unlike PlayBrowserStation
// it stores nothing and counts no click. An unknown or unplayable station is ErrNotFound.
func (s *Service) browserStream(ctx context.Context, uuid string) (playback.Stream, error) {
	found, err := s.stationList(ctx, "stations/byuuid", url.Values{"uuids": {uuid}})
	if err != nil {
		return playback.Stream{}, err
	}
	if len(found) == 0 {
		return playback.Stream{}, ErrNotFound
	}
	cached := browser.Cache(found[:1], s.now().Unix())
	if len(cached) == 0 {
		return playback.Stream{}, ErrNotFound
	}
	return playback.Stream{URL: cached[0].URL}, nil
}

// Identity patterns: the MAC of an old radio (XML) and the R-ID of a new radio (JSON), as the legacy app
// wrote them.
var (
	macPattern = regexp.MustCompile(`^[0-9a-f]{28,40}$`)
	ridPattern = regexp.MustCompile(`^[0-9A-Z]{10,20}$`)
)

// ValidMAC reports whether s has the form of a MAC.
func ValidMAC(s string) bool { return macPattern.MatchString(s) }

// ValidRID reports whether s has the form of an R-ID.
func ValidRID(s string) bool { return ridPattern.MatchString(s) }

// RadioByToken returns the radio of a utility token (radio_token), which the stream and logo routes accept
// from the radio. Unlike RegisterRadio it never creates a radio: an unknown or malformed token is ErrNotFound.
func (s *Service) RadioByToken(ctx context.Context, token string) (store.Radio, error) {
	return s.store.RadioByToken(ctx, token)
}
