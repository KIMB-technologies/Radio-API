package service

import (
	"context"
	"log"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/media/ownstreams"
	"kimb-technologies.eu/radio-api/internal/store"
)

// Own streams are the streams of the server, the same for all radios: the entries of the JSON list at
// STREAM_JSON, with the IDs 1 to 999 (see package ownstreams). A live stream is a station. A stream that is
// not live is shown as an episode without a number, so that the radio can seek in it. Own streams are not
// recorded in Recent.

// OwnStreamsEnabled reports whether STREAM_JSON is set.
func (s *Service) OwnStreamsEnabled() bool {
	return s.streams != nil
}

// ownStreams returns the own streams, or nil when they are off. A list that cannot be read is logged, and the
// last list that was read is returned.
func (s *Service) ownStreams(ctx context.Context) []ownstreams.Stream {
	if s.streams == nil {
		return nil
	}
	list, err := s.streams.List(ctx)
	if err != nil {
		log.Printf("service: %v", err)
	}
	return list
}

// ownStream returns the own stream with the ID id.
func (s *Service) ownStream(ctx context.Context, id int) (ownstreams.Stream, bool) {
	for _, st := range s.ownStreams(ctx) {
		if st.ID == id {
			return st, true
		}
	}
	return ownstreams.Stream{}, false
}

// ownLink is the link of an own stream for the radio rd: a stream of this server when it is proxied, else its URL.
func ownLink(rd store.Radio, st ownstreams.Stream) Link {
	if st.Proxy {
		return Link{RadioID: rd.ID, StreamID: strconv.Itoa(st.ID)}
	}
	return Link{URL: st.URL}
}

// ownEntry is the entry of an own stream: a station, or an episode without a number when it is not live.
func (s *Service) ownEntry(rd store.Radio, st ownstreams.Stream) Entry {
	place := Place{Kind: PlaceStation, ID: st.ID}
	link := ownLink(rd, st)
	var e Entry
	// sort based on the ids
	if st.Live {
		e = stationEntry(st.Name, place, link, num(st.ID), false)
	} else {
		// sorted by ID among the episodes, as the legacy app sorts them (epZ==<id>==)
		e = Entry{Kind: EntryEpisode, Name: st.Name, Title: st.Name, Place: place, Stream: link, Key: sortKey("ra", num(st.ID), false)}
	}
	e.Logo = s.logo(rd.ID, strconv.Itoa(st.ID), st.Logo)
	return e
}

// OwnStreams returns the own streams for the radio rd: the episodes (not live) by ID, then the stations by name,
// as the legacy app sorts them. Its previous page is the start page. With STREAM_JSON off or an empty list the
// listing is empty.
func (s *Service) OwnStreams(ctx context.Context, rd store.Radio) (Listing, error) {
	l := Listing{Title: "Stream", Self: Place{Kind: PlaceOwnStreams}, Prev: Place{Kind: PlaceRoot}}
	for _, st := range s.ownStreams(ctx) {
		l.add(s.ownEntry(rd, st))
	}
	sortEntries(l.Entries)
	return l, nil
}

// IsOwnStreamID reports whether id is the number of an own stream of the server (1 to 999), not an item of the
// database. The Radio-API answers these numbers from the own streams, see Station.
func IsOwnStreamID(id int) bool {
	return id < firstStationID
}

// ownDetail returns the own stream with the ID id, as its details. The previous page is the list of own streams.
// An unknown ID, or one that is not in the list, is ErrNotFound.
func (s *Service) ownDetail(ctx context.Context, rd store.Radio, id int) (Detail, error) {
	prev := Place{Kind: PlaceOwnStreams}
	st, ok := s.ownStream(ctx, id)
	if !ok {
		return Detail{Prev: prev}, fail(ErrNotFound, "stream not found", nil)
	}
	return Detail{Prev: prev, Entry: s.ownEntry(rd, st)}, nil
}

// ownStreamOf returns the stream that the stream route plays for the own stream ID: a proxied stream is streamed
// by the server, any other is sent to its URL. An ID that is not in the list, or an entry without a valid URL, is
// ErrNotFound.
func (s *Service) ownStreamOf(ctx context.Context, id int) (Stream, error) {
	st, ok := s.ownStream(ctx, id)
	if !ok || st.URL == "" {
		return Stream{}, fail(ErrNotFound, "stream not found", nil)
	}
	return Stream{URL: st.URL, Proxy: st.Proxy}, nil
}

// ownImageSource returns the outside logo of the own stream with the ID id, for the image route.
func (s *Service) ownImageSource(ctx context.Context, id int) (string, error) {
	st, ok := s.ownStream(ctx, id)
	if !ok {
		return "", fail(ErrNotFound, "stream not found", nil)
	}
	return st.Logo, nil
}
