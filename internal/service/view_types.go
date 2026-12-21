package service

import (
	"fmt"
	"sort"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/utils/natural"
)

// The views of a radio are the pages of its tree: the start page, the sections (all stations or all
// podcasts), categories, podcasts and their episodes, stations, Recent and the Radio-Browser views.
// The service returns them as typed values. Each adapter (the JSON API, the Radio XML and JSON
// protocols) turns a Place into its own link, and the sort order of the entries is the one of the
// legacy app, so every adapter shows the same tree in the same order.

// PlaceKind tells which page of the tree a Place is.
type PlaceKind int

const (
	PlaceNone       PlaceKind = iota // no place, e.g. no previous page
	PlaceRoot                        // the start page of the radio
	PlaceSection                     // all stations or all podcasts without a category; Type tells which
	PlaceCategory                    // a category; Type limits it to stations or podcasts, empty for both
	PlacePodcast                     // the episodes of the podcast ID
	PlaceStation                     // a station: ID for an item of the radio, UUID for a Radio-Browser station
	PlaceEpisode                     // episode Episode of the podcast ID
	PlaceRecent                      // the last streams of the radio
	PlaceOwnStreams                  // the own streams of the server (STREAM_JSON), the list of the Stream directory
	PlaceBrowse                      // a Radio-Browser page: the overview (By empty), a menu (Term empty) or a list
	PlaceGUI                         // the web GUI of the radio (the GUI-Code directory); the adapters link it themselves
)

// Place is a page of the tree of a radio, the target of a link.
type Place struct {
	Kind    PlaceKind
	Type    string // Section and Category: store.KindStation or store.KindPodcast, empty for both kinds
	ID      int    // Category, Podcast, Station: the item or category ID; Episode: the podcast ID
	Name    string // Category: its name
	Episode int    // Episode: the 1-based episode number
	UUID    string // Station of Radio-Browser: the station UUID
	By      string // Browse: the Radio-Browser list ("languages", "countries", "states", ...); empty for the overview
	Term    string // Browse: the term of the list; empty for the menu of By
	Offset  int    // Browse: the offset of the page
}

// EntryKind is the kind of an Entry.
type EntryKind int

const (
	EntryDir     EntryKind = iota // a link to another page
	EntryStation                  // a station: it plays, or opens its details
	EntryPodcast                  // a podcast: opens its episodes
	EntryEpisode                  // an episode: it plays, or opens its details
)

// Entry is one line of a Listing, or the one entry of a Detail.
type Entry struct {
	Kind  EntryKind
	Name  string // directory, station or podcast name; for an episode the name of its podcast
	Title string // episode title
	Desc  string
	Logo  Image
	// Place is where the entry leads: a directory, a podcast, the details of a station or an episode.
	Place Place
	// Stream is how a station or an episode plays. In a Listing it is not resolved, in a Detail it is.
	Stream Link
	Unread bool // episode: not finished yet
	Last   bool // directory: the last entry of its list ("next page")
	// Favorite is set for entries of a favorite category, which sort first.
	Favorite bool
	// Order sorts the entries of one kind; empty sorts them by name.
	Order string
	// Key is the sort key of the entry, see sortKey.
	Key string
}

// Link is where a station or an episode plays. A stream of this server is named by its radio and its stream
// ID; the adapter builds the path (/api/radios/{RadioID}/utils/stream/{StreamID}) and adds its own identity.
// Nextcloud is set for a Nextcloud station, whose path is /utils/nextcloud/{StreamID} instead.
// Otherwise URL is an address outside, and StreamID is empty.
type Link struct {
	RadioID   int
	StreamID  string
	Nextcloud bool
	URL       string
}

// Listing is a page of a radio: its entries, sorted by Key.
type Listing struct {
	Title   string  // the title of the page, as the legacy app shows it
	Self    Place   // the page itself
	Prev    Place   // the previous page; PlaceNone for none
	Entries []Entry // sorted by Key
}

// Detail is the view of one station or episode, with the page it was opened from.
type Detail struct {
	Prev  Place
	Entry Entry
}

// sortKey builds the sort key of an entry. The prefix orders the kinds, "==" separates the value.
// Favorites get the prefix "A" in front, and so sort first.
func sortKey(prefix, value string, fav bool) string {
	if fav {
		prefix = "A" + prefix
	}
	return prefix + "==" + value
}

// sortOr returns value, or name if value is empty.
func sortOr(value, name string) string {
	if value == "" {
		return name
	}
	return value
}

// dirEntry returns a link to another page. A last directory ("next page") sorts after the others.
func dirEntry(name string, place Place, last bool, order string, fav bool) Entry {
	prefix := "dir"
	if last {
		prefix = "zdir"
	}
	return Entry{
		Kind: EntryDir, Name: name, Place: place, Last: last, Order: order, Favorite: fav,
		Key: sortKey(prefix, sortOr(order, name), fav),
	}
}

// stationEntry returns a station that plays through stream.
func stationEntry(name string, place Place, stream Link, order string, fav bool) Entry {
	return Entry{
		Kind: EntryStation, Name: name, Place: place, Stream: stream, Order: order, Favorite: fav,
		Key: sortKey("ra", sortOr(order, name), fav),
	}
}

// podcastEntry returns a podcast that opens its episodes.
func podcastEntry(name string, place Place, order string, fav bool) Entry {
	return Entry{
		Kind: EntryPodcast, Name: name, Place: place, Order: order, Favorite: fav,
		Key: sortKey("pod", sortOr(order, name), fav),
	}
}

// episodeEntry returns an episode of the podcast with the name podcast. Unread episodes sort first, then
// by podcast and episode number.
func episodeEntry(podcast string, place Place, title string, unread bool, stream Link) Entry {
	prefix := "epZ"
	if unread {
		prefix = "epA"
	}
	return Entry{
		Kind: EntryEpisode, Name: podcast, Title: title, Place: place, Stream: stream, Unread: unread,
		Key: sortKey(prefix, fmt.Sprintf("%d==%d", place.ID, place.Episode), false),
	}
}

// add appends an entry to the listing.
func (l *Listing) add(e Entry) {
	l.Entries = append(l.Entries, e)
}

// sortEntries sorts the entries naturally by their keys.
func sortEntries(es []Entry) {
	sort.SliceStable(es, func(i, j int) bool {
		return natural.Less(es[i].Key, es[j].Key)
	})
}

// num returns the decimal form of n.
func num(n int) string {
	return strconv.Itoa(n)
}
