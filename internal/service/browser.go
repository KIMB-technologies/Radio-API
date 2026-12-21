package service

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/store"
)

// searchLimit is the number of stations a Radio-Browser search returns.
const searchLimit = browser.SearchLimit

// stationList returns the Radio-Browser stations of a path and query. Answers are kept in memory for
// the cache lifetime, so a view opened often does not call Radio-Browser each time. A failure is ErrUpstream.
func (s *Service) stationList(ctx context.Context, path string, query url.Values) ([]browser.Station, error) {
	key := path + "?" + query.Encode()
	if list, ok := s.stations.Get(key); ok {
		return list, nil
	}
	list, err := s.browser.Stations(ctx, path, query)
	if err != nil {
		return nil, fail(ErrUpstream, "Radio-Browser could not be reached", fmt.Errorf("stations %s: %w", path, err))
	}
	s.stations.Set(key, list)
	return list, nil
}

// entryList returns the Radio-Browser names (languages, tags, countries, states) of a path and query,
// cached like stationList.
func (s *Service) entryList(ctx context.Context, path string, query url.Values) ([]browser.Entry, error) {
	key := path + "?" + query.Encode()
	if list, ok := s.entries.Get(key); ok {
		return list, nil
	}
	list, err := s.browser.Entries(ctx, path, query)
	if err != nil {
		return nil, fail(ErrUpstream, "Radio-Browser could not be reached", fmt.Errorf("entries %s: %w", path, err))
	}
	s.entries.Set(key, list)
	return list, nil
}

// BrowserStations returns the Radio-Browser stations of a path (e.g. "stations/bytagexact/jazz") and query,
// cached in memory. It is the lookup of the Radio-Browser views and does not touch the listening state.
func (s *Service) BrowserStations(ctx context.Context, path string, query url.Values) ([]browser.Station, error) {
	return s.stationList(ctx, path, query)
}

// BrowserEntries returns a Radio-Browser list of names (e.g. "countries", "states/<country>/"), cached in memory.
func (s *Service) BrowserEntries(ctx context.Context, path string, query url.Values) ([]browser.Entry, error) {
	return s.entryList(ctx, path, query)
}

// SearchQuery returns the query of a Radio-Browser search by name: the most clicked stations that work.
func SearchQuery(name string) url.Values {
	return url.Values{
		"name":       {name},
		"order":      {"clickcount"},
		"limit":      {strconv.Itoa(searchLimit)},
		"hidebroken": {"true"},
	}
}

// SearchStations finds Radio-Browser stations by name, most clicked first, and keeps them in the
// station cache of the store. The name is required.
func (s *Service) SearchStations(ctx context.Context, name string) ([]store.BrowserStation, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fail(ErrInvalid, "name is required", nil)
	}
	found, err := s.stationList(ctx, "stations/search", SearchQuery(name))
	if err != nil {
		return nil, err
	}
	cached := browser.Cache(found, s.now().Unix())
	if err := s.store.UpsertBrowserStations(ctx, cached); err != nil {
		return nil, err
	}
	return cached, nil
}

// LastStreams returns the last streams of the content radio of rd, newest first: its stations and podcasts
// that were played, and the Radio-Browser stations.
func (s *Service) LastStreams(ctx context.Context, rd store.Radio) ([]store.RecentStream, error) {
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return nil, err
	}
	return s.store.ListLastStreams(ctx, key)
}

// BrowserLastStreams returns the Radio-Browser stations of LastStreams, newest first.
func (s *Service) BrowserLastStreams(ctx context.Context, rd store.Radio) ([]store.BrowserStation, error) {
	list, err := s.LastStreams(ctx, rd)
	if err != nil {
		return nil, err
	}
	var out []store.BrowserStation
	for _, rs := range list {
		if rs.Browser != nil {
			out = append(out, *rs.Browser)
		}
	}
	return out, nil
}

// PlayBrowserStation plays the Radio-Browser station with the UUID uuid for rd: the station is cached,
// remembered as last stream of the content radio, and its click is counted at Radio-Browser. It returns
// the station, whose URL is the stream. An unknown station is ErrNotFound.
func (s *Service) PlayBrowserStation(ctx context.Context, rd store.Radio, uuid string) (browser.Station, error) {
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return browser.Station{}, err
	}
	found, err := s.stationList(ctx, "stations/byuuid", url.Values{"uuids": {uuid}})
	if err != nil {
		return browser.Station{}, err
	}
	now := s.now().Unix()
	if len(found) == 0 {
		return browser.Station{}, ErrNotFound
	}
	cached := browser.Cache(found[:1], now)
	if len(cached) == 0 {
		// the station exists but cannot be played (e.g. no http URL)
		return browser.Station{}, ErrNotFound
	}
	if err := s.store.UpsertBrowserStations(ctx, cached); err != nil {
		return browser.Station{}, err
	}
	if err := s.store.AddLastStream(ctx, key, cached[0].UUID, now); err != nil {
		return browser.Station{}, err
	}
	s.browser.Click(uuid)
	return found[0], nil
}
