package radioapi

import (
	"fmt"
	"sort"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/natural"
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

// Status tells how much a station or episode is shown (legacy OutputPlayStatus).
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

	// Key is the sort key: a prefix that orders the kinds, "==", then the value.
	// The prefix "A" marks favorites, "z" the last entry of a directory.
	Key string

	ID        string // station (numeric item ID or 32 hex Radio-Browser ID) or podcast (numeric item ID)
	PodcastID string // episode: podcast item ID
	EpisodeID int    // episode: 1-based episode number

	Name    string // directory, station or podcast name; for episodes the podcast name
	Title   string // episode title
	URL     string
	Desc    string
	Logo    string
	Top     bool   // episode is unread
	Last    bool   // directory is the last entry
	Service string // index entries only: "radio" or "feed"
}

// Page is the answer to one request, before a format writer turns it into
// XML or JSON.
type Page struct {
	Text  Text
	Prev  string // URL of the previous page, empty for none
	Self  string // URL of this page
	Title string // title of this page, used for the id of the JSON API
	Index bool   // JSON airable index (only for the empty path of the JSON API)

	Entries []Entry
}

// newPage returns the default page of a request: index title, own URL.
func newPage(t Text) Page {
	return Page{Text: t, Self: t.URL("?go=initial"), Title: "Index"}
}

// sortKey builds the legacy sort key. Favorites get the prefix "A" in front.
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

// num returns the decimal form of n for sort keys.
func num(n int) string {
	return strconv.Itoa(n)
}

func dirEntry(name, url string, last bool, order string, fav bool) Entry {
	prefix := "dir"
	if last {
		prefix = "z" + prefix
	}
	return Entry{
		Kind: KindDir, Name: name, URL: url, Last: last,
		Key: sortKey(prefix, sortOr(order, name), fav),
	}
}

func stationEntry(id, name, url string, status Status, desc, logo, order string, fav bool) Entry {
	return Entry{
		Kind: KindStation, Status: status, ID: id, Name: name, URL: url,
		Desc: desc, Logo: logo,
		Key: sortKey("ra", sortOr(order, name), fav),
	}
}

func podcastEntry(id, name, url, order string, fav bool) Entry {
	return Entry{
		Kind: KindPodcast, ID: id, Name: name, URL: url,
		Key: sortKey("pod", sortOr(order, name), fav),
	}
}

// episodeEntry sorts unread episodes first, then by podcast and episode number.
func episodeEntry(podcastID string, episodeID int, podcast, title, url, desc, logo string, top bool, status Status) Entry {
	prefix := "epZ"
	if top {
		prefix = "epA"
	}
	return Entry{
		Kind: KindEpisode, Status: status, PodcastID: podcastID, EpisodeID: episodeID,
		Name: podcast, Title: title, URL: url, Desc: desc, Logo: logo, Top: top,
		Key: sortKey(prefix, fmt.Sprintf("%s==%d", podcastID, episodeID), false),
	}
}

// add appends an entry to the page.
func (p *Page) add(e Entry) {
	p.Entries = append(p.Entries, e)
}

// addDir appends a directory that is not the last entry, sorted by its name.
func (p *Page) addDir(name, url string) {
	p.add(dirEntry(name, url, false, "", false))
}

// finish sorts the entries naturally by their keys and cuts the page to MaxItems.
func (p *Page) finish() {
	sort.SliceStable(p.Entries, func(i, j int) bool {
		return natural.Less(p.Entries[i].Key, p.Entries[j].Key)
	})
	if len(p.Entries) > MaxItems {
		p.Entries = p.Entries[:MaxItems]
	}
}
