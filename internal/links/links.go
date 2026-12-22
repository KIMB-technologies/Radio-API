// Package links builds the paths that the adapters give for the views of the service: the pages of a radio's
// tree, and the stream and logo routes of this server. The JSON views (/api/radios/{id}/radio/...) and the
// Radio-API protocols (/xml, /frontiersmart) map a service.Place to a path the same way. Each has its own
// prefix, its own paths of a station or an episode, and its own escaping. The adapters add the host and,
// for a radio, its radio_token.
package links

import (
	"fmt"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// DefaultImage is the path of the default logo, for an entry without one.
const DefaultImage = "/logo-default.png"

// Tree builds the paths of the pages of a radio's tree.
type Tree struct {
	// Prefix is the path of the start page, with a leading slash, e.g. "/xml" or "/api/radios/5/radio".
	Prefix string
	// Escape escapes the Radio-Browser list and term, each one path segment.
	Escape func(string) string
	// Station and Episode return the path of the details of a station (by StationID) or an episode (by EpisodeID).
	Station, Episode func(id string) string
}

// Path returns the path of the place p, or "" for PlaceNone.
func (t Tree) Path(p service.Place) string {
	switch p.Kind {
	case service.PlaceRoot, service.PlaceGUI:
		return t.Prefix
	case service.PlaceSection:
		if p.Type == store.KindPodcast {
			return t.Prefix + "/podcasts"
		}
		return t.Prefix + "/stations"
	case service.PlaceCategory:
		path := t.Prefix + "/category/" + strconv.Itoa(p.ID)
		if p.Type != "" {
			path += "?type=" + p.Type
		}
		return path
	case service.PlacePodcast:
		return t.Prefix + "/podcast/" + strconv.Itoa(p.ID)
	case service.PlaceStation:
		return t.Station(StationID(p))
	case service.PlaceEpisode:
		return t.Episode(EpisodeID(p))
	case service.PlaceRecent:
		return t.Prefix + "/recent"
	case service.PlaceOwnStreams:
		return t.Prefix + "/own-streams"
	case service.PlaceBrowse:
		path := t.Prefix + "/radio-browser"
		if p.By != "" {
			path += "/" + t.Escape(p.By)
		}
		if p.Term != "" {
			path += "/" + t.Escape(p.Term)
		}
		if p.Offset > 0 {
			path += "?offset=" + strconv.Itoa(p.Offset)
		}
		return path
	}
	return ""
}

// StationID is the ID of a station place: its item ID (or own stream ID), or the 32 hex digits of a
// Radio-Browser station.
func StationID(p service.Place) string {
	if p.UUID != "" {
		return browser.StationID(p.UUID)
	}
	return strconv.Itoa(p.ID)
}

// EpisodeID is the ID of an episode place: <podcast ID>X<number>. An own stream that is not live is an episode
// without a number, so its ID is the stream ID alone.
func EpisodeID(p service.Place) string {
	if p.Episode == 0 {
		return strconv.Itoa(p.ID)
	}
	return fmt.Sprintf("%dX%d", p.ID, p.Episode)
}

// Stream returns the path of the stream of l on this server: the stream route, or the Nextcloud route for a
// Nextcloud station. It is "" when l is an address outside (l.URL).
func Stream(l service.Link) string {
	switch {
	case l.StreamID == "":
		return ""
	case l.Nextcloud:
		return fmt.Sprintf("/api/radios/%d/utils/nextcloud/%s", l.RadioID, l.StreamID)
	}
	return fmt.Sprintf("/api/radios/%d/utils/stream/%s", l.RadioID, l.StreamID)
}

// Image returns the path of the image route for img on this server. It is "" when img is a logo outside
// (img.URL) or no logo.
func Image(img service.Image) string {
	if img.ImageID == "" {
		return ""
	}
	return fmt.Sprintf("/api/radios/%d/utils/image/%s", img.RadioID, img.ImageID)
}
