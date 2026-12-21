package radioapi

import (
	"sort"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/utils/natural"
	"kimb-technologies.eu/radio-api/internal/service"
)

// MaxItems is the most entries of one page. More entries make the radio crash.
const MaxItems = 200

// Kind is the kind of an Entry.
type Kind int

const (
	KindDir Kind = iota
	KindStation
	KindPodcast
	KindEpisode
)

// Status tells how much a station or episode is shown: listed, selected, or selected to play.
type Status int

const (
	StatusInfo Status = iota // listed, not selected
	StatusFull               // selected, with description and logo
	StatusPlay               // selected to play
)

// Entry is one item of a Page. A format writer decides how it looks on the wire.
type Entry struct {
	Kind   Kind
	Status Status

	// Key is the sort key of the service view (see service.Entry); the order is kept by Page.finish.
	Key string

	ID        string // station (numeric item ID or 32 hex Radio-Browser ID) or podcast (numeric item ID)
	PodcastID string // episode: podcast item ID
	EpisodeID int    // episode: 1-based episode number; 0 for an own stream that is not live (its ID is PodcastID)

	Name  string // directory, station or podcast name; for episodes the podcast name
	Title string // episode title

	// URL is the page a directory opens, or the stream of a station or an episode (its audio, or a link the
	// radio resolves).
	URL string
	// Page is the page of a station or an episode: its details. Its protocol link is built by the Format.
	Page string
	// Play is the page that plays a station or an episode (the stream link of the JSON protocol).
	Play string

	Desc    string
	Logo    service.Image
	Top     bool   // episode is unread
	Last    bool   // directory is the last entry
	Service string // index entries only: "radio" or "feed"
}

// EpisodeKey is the ID of an episode: the podcast ID and the episode number, joined with X (1001X2). An own
// stream that is not live is an episode without a number, so its ID is the stream ID alone, as in the legacy app.
func (e Entry) EpisodeKey() string {
	if e.EpisodeID == 0 {
		return e.PodcastID
	}
	return e.PodcastID + "X" + strconv.Itoa(e.EpisodeID)
}

// Page is the answer to one request, before a format writer turns it into XML or JSON.
type Page struct {
	Text  Text
	Prev  string // URL of the previous page, empty for none
	Self  string // URL of this page
	Title string // title of this page, used for the id of the JSON API
	Index bool   // JSON airable index (only for the root of the JSON API)

	Entries []Entry
}

// add appends an entry to the page.
func (p *Page) add(e Entry) {
	p.Entries = append(p.Entries, e)
}

// addDir appends a message as a directory that is not the last entry. The legacy app sorts such a message
// by its name, among the directories.
func (p *Page) addDir(name, url string) {
	p.add(Entry{Kind: KindDir, Name: name, URL: url, Key: "dir==" + name})
}

// sortEntries sorts the entries naturally by their keys, as the legacy app does.
func sortEntries(es []Entry) {
	sort.SliceStable(es, func(i, j int) bool {
		return natural.Less(es[i].Key, es[j].Key)
	})
}

// finish sorts the entries naturally by their keys and cuts the page to MaxItems.
func (p *Page) finish() {
	sortEntries(p.Entries)
	if len(p.Entries) > MaxItems {
		p.Entries = p.Entries[:MaxItems]
	}
}
