package service

import (
	"context"
	"errors"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/store"
)

// Station returns the details of the station id of rd. An ID below 1000 is an own stream of the server, whose
// details are returned as they are (an own stream that is not live is an episode, see own_streams.go). With
// record, the station is recorded as played: it moves to the front of Recent (a Nextcloud station is shown,
// but not recorded, as its stream is not supported yet). The previous page is its category of stations, or
// the section of stations. A podcast or an unknown item is ErrNotFound.
func (s *Service) Station(ctx context.Context, rd store.Radio, id int, record bool) (Detail, error) {
	if id < firstStationID {
		// an own stream is not a station of the database, and is not recorded in Recent
		return s.ownDetail(ctx, rd, id)
	}
	cg, err := s.loadCatalog(ctx, rd)
	if err != nil {
		return Detail{}, err
	}
	found, ok := cg.find(id)
	if !ok || found.item.Kind != store.KindStation {
		return Detail{Prev: Place{Kind: PlaceSection, Type: store.KindStation}}, fail(ErrNotFound, "station not found", nil)
	}
	prev := Place{Kind: PlaceSection, Type: store.KindStation}
	if found.category != "" {
		prev = Place{Kind: PlaceCategory, Type: store.KindStation, ID: cg.ids[found.category], Name: found.category}
	}
	if record {
		if _, _, err := s.PlayItem(ctx, rd, id); err != nil && !errors.Is(err, ErrUnsupported) {
			return Detail{Prev: prev}, err
		}
	}
	fav := cg.favorite[found.category]
	e := stationEntry(found.item.Name, Place{Kind: PlaceStation, ID: id}, stationLink(rd, found.item), "", fav)
	e.Desc, e.Logo = found.item.Description, s.logo(rd.ID, strconv.Itoa(found.item.ID), found.item.Logo)
	return Detail{Prev: prev, Entry: e}, nil
}

// Episode returns the details of episode n of the podcast id of rd, and starts it: the episode becomes the
// started one of its podcast, is read from now on, and the podcast is recorded in Recent (see PlayEpisode).
// The previous page is the podcast. The stream is resolved, as it is for playing.
func (s *Service) Episode(ctx context.Context, rd store.Radio, id, n int) (Detail, error) {
	prev := Place{Kind: PlacePodcast, ID: id}
	playing, err := s.PlayEpisode(ctx, rd, id, n)
	if errors.Is(err, ErrInvalid) {
		// Only a podcast has episodes: any other item is not found as an episode.
		err = fail(ErrNotFound, "episode not found", nil)
	}
	if err != nil {
		return Detail{Prev: prev}, err
	}
	e := episodeEntry(playing.Podcast.Feed.Title, Place{Kind: PlaceEpisode, ID: id, Episode: n}, playing.Episode.Title, false,
		s.episodeLink(ctx, rd, playing.Podcast.Item, n, playing.Episode.URL, true))
	e.Desc, e.Logo = playing.Episode.Description, s.logo(rd.ID, strconv.Itoa(id), playing.Podcast.Feed.Logo)
	return Detail{Prev: prev, Entry: e}, nil
}

// RadioBrowserStation returns the Radio-Browser station with the UUID uuid, and plays it: it is recorded as
// the last stream of the content radio and its click is counted at Radio-Browser (see PlayBrowserStation).
// The previous page is the Radio-Browser overview. A station that cannot be found is ErrNotFound.
func (s *Service) RadioBrowserStation(ctx context.Context, rd store.Radio, uuid string) (Detail, error) {
	prev := Place{Kind: PlaceBrowse}
	st, err := s.PlayBrowserStation(ctx, rd, uuid)
	if err != nil {
		return Detail{Prev: prev}, err
	}
	e := stationEntry(st.Name, Place{Kind: PlaceStation, UUID: browser.StationID(st.StationUUID)}, Link{URL: st.URL}, "", false)
	e.Desc = st.Tags + " - " + st.Country
	// the image ID is the station ID: the 32 hex digits, without the dashes of the UUID
	e.Logo = s.logo(rd.ID, browser.StationID(st.StationUUID), st.Favicon)
	return Detail{Prev: prev, Entry: e}, nil
}
