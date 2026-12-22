package radioapi

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// Builder builds the pages of one request of a radio. The adapters call its methods with the values of their
// routes; it asks the service for the views and turns them into pages with the texts and the links of the
// format of the request. Every page links to the same tree, whatever the protocol.
type Builder struct {
	core   *Core
	ctx    context.Context
	rd     store.Radio
	t      Text
	format Format
}

// Index is the airable index of the JSON protocol: the two services of a radio, both opening the root.
func (b *Builder) Index() Page {
	p := b.page()
	p.Self = b.t.URL("")
	p.Index = true
	p.add(Entry{Kind: KindDir, Name: "Radio", URL: b.root(), Key: "dir==Radio", Service: "radio"})
	p.add(Entry{Kind: KindDir, Name: "Podcast", URL: b.root(), Key: "dir==Podcast", Service: "feed"})
	return p
}

// Root is the start page of the radio: the sections, Recent, the Radio-Browser overview and the GUI-Code.
// Any path the protocol does not know is answered with it.
func (b *Builder) Root() (Page, error) {
	l, err := b.service().Root(b.ctx, b.rd)
	if err != nil {
		return Page{}, err
	}
	return b.list(l), nil
}

// Section lists the stations (kind store.KindStation) or the podcasts (kind store.KindPodcast) without a
// category, after the categories of that kind.
func (b *Builder) Section(kind string) (Page, error) {
	l, err := b.service().Section(b.ctx, b.rd, kind)
	if err != nil {
		return Page{}, err
	}
	return b.list(l), nil
}

// Category lists the items of kind (empty for both kinds) in the category with the ID idText.
func (b *Builder) Category(idText, kind string) (Page, error) {
	id, ok := numberOf(idText)
	if !ok {
		return b.message(msgNoCategory), nil
	}
	l, err := b.service().Category(b.ctx, b.rd, id, kind)
	switch {
	case errors.Is(err, service.ErrNotFound):
		return b.message(msgNoCategory), nil
	case err != nil:
		return Page{}, err
	}
	return b.list(l), nil
}

// Podcast lists the episodes of the podcast with the ID idText, unread ones first. A podcast that does not
// exist, or a feed that cannot be loaded, gives an empty list, as the legacy app did.
func (b *Builder) Podcast(idText string) (Page, error) {
	id, ok := numberOf(idText)
	if !ok {
		p := b.page()
		p.Prev = b.place(service.Place{Kind: service.PlaceSection, Type: store.KindPodcast})
		return p, nil
	}
	l, err := b.service().PodcastView(b.ctx, b.rd, id)
	switch {
	case errors.Is(err, service.ErrNotFound):
		p := b.page()
		p.Prev = b.place(l.Prev)
		return p, nil
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioapi: podcast %d: %s", id, service.LogText(err))
	case err != nil:
		return Page{}, err
	}
	p := b.page()
	p.Self, p.Title, p.Prev = b.place(l.Self), l.Title, b.place(l.Prev)
	for _, e := range l.Entries {
		en := b.entry(e, StatusInfo)
		if en.Top {
			en.Title = "*" + en.Title
		}
		p.add(en)
	}
	return p, nil
}

// Recent lists the last streams of the radio, newest first.
func (b *Builder) Recent() (Page, error) {
	l, err := b.service().Recent(b.ctx, b.rd)
	if err != nil {
		return Page{}, err
	}
	p := b.list(l)
	if len(p.Entries) == 0 {
		p.addDir(msgNoRecent, b.root())
	}
	return p, nil
}

// OwnStreams lists the own streams of the server (STREAM_JSON). Without them the list says so.
func (b *Builder) OwnStreams() (Page, error) {
	l, err := b.service().OwnStreams(b.ctx, b.rd)
	if err != nil {
		return Page{}, err
	}
	p := b.list(l)
	if len(p.Entries) == 0 {
		p.addDir(msgNoStreams, b.root())
	}
	return p, nil
}

// Browse answers a Radio-Browser page: the overview (by and term empty), a menu (term empty), or a list of
// stations or states (by and term). The page is kept as the last Radio-Browser page of the radio, so that a
// station played from it links back to it.
func (b *Builder) Browse(by, term string, offset int) (Page, error) {
	svc := b.service()
	if by != "" || term != "" {
		svc.SetLastBrowse(b.rd.ID, service.Place{Kind: service.PlaceBrowse, By: by, Term: term, Offset: offset})
	}
	l, err := svc.Browse(b.ctx, by, term, offset)
	p := b.page()
	p.Self, p.Title, p.Prev = b.place(l.Self), l.Title, b.place(l.Prev)
	switch {
	case errors.Is(err, service.ErrInvalid):
		p.addDir(msgInvalidBrowse, b.root())
		return p, nil
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioapi: browse %q %q: %s", by, term, service.LogText(err))
	case err != nil:
		return Page{}, err
	}
	for _, e := range l.Entries {
		p.add(b.entry(e, StatusInfo))
	}
	if errors.Is(err, service.ErrUpstream) {
		p.addDir(msgBrowseFailed, b.root())
	}
	return p, nil
}

// Station answers a station: its details, or with play its play. The ID is the item ID of the radio, the
// number of an own stream of the server, or the Radio-Browser UUID. A play is recorded in Recent.
func (b *Builder) Station(id string, play bool) (Page, error) {
	if browser.IsStationID(id) {
		return b.browserStation(id, play)
	}
	n, ok := numberOf(id)
	if !ok {
		return b.notFound(), nil
	}
	d, err := b.service().Station(b.ctx, b.rd, n, play)
	switch {
	case errors.Is(err, service.ErrNotFound):
		return b.notFound(), nil
	case err != nil:
		return Page{}, err
	}
	p := b.page()
	p.Title = "Play Stream"
	p.Prev = b.place(d.Prev)
	en := b.entry(d.Entry, playStatus(play))
	p.Self = selfOf(en, play)
	p.add(en)
	return p, nil
}

// Episode answers an episode: its details, or with play its play. The ID is "<podcast ID>X<number>", or the
// number of an own stream that is not live. An episode is started and read, as the legacy app marks it.
func (b *Builder) Episode(id string, play bool) (Page, error) {
	if m := episodeSearch.FindStringSubmatch(id); m != nil {
		pod, pok := numberOf(m[1])
		nr, nok := numberOf(m[2])
		if pok && nok {
			return b.episode(pod, nr, play)
		}
		return b.notFound(), nil
	}
	if n, ok := numberOf(id); ok && service.IsOwnStreamID(n) {
		return b.Station(id, play)
	}
	return b.notFound(), nil
}

// Search answers the XML search (BrowseXML/Search.asp with sSearchtype 3 or 5): the station or episode with
// the ID search. The radio sends it to play the item, so it is recorded as a play.
func (b *Builder) Search(search string) (Page, error) {
	if episodeSearch.MatchString(search) {
		return b.Episode(search, true)
	}
	if _, ok := numberOf(search); ok || browser.IsStationID(search) {
		return b.Station(search, true)
	}
	return b.notFound(), nil
}

// episode answers the episode nr of the podcast pod. The IDs are numbers, so a zero-padded ID (01002X01) is the
// same episode as 1002X1, and the answer names it in the canonical form. A podcast or episode that does not
// exist, or a feed that cannot be loaded, gives an empty page with the podcast as its previous page.
func (b *Builder) episode(pod, nr int, play bool) (Page, error) {
	p := b.page()
	p.Title = "Play Episode"
	p.Prev = b.place(service.Place{Kind: service.PlacePodcast, ID: pod})
	p.Self = b.item(KindEpisode, fmt.Sprintf("%dX%d", pod, nr), play)
	d, err := b.service().Episode(b.ctx, b.rd, pod, nr)
	switch {
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioapi: play episode %d of %d: %s", nr, pod, service.LogText(err))
		return p, nil
	case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrInvalid):
		return p, nil
	case err != nil:
		return Page{}, err
	}
	en := b.entry(d.Entry, playStatus(play))
	p.Self = selfOf(en, play)
	p.add(en)
	return p, nil
}

// browserStation answers a Radio-Browser station by its UUID, and plays it: it is recorded as the last stream
// of the radio and its click is counted. Its previous page is the last Radio-Browser page of the radio.
func (b *Builder) browserStation(id string, play bool) (Page, error) {
	p := b.page()
	p.Title = "Play Station"
	if last, ok := b.service().LastBrowse(b.rd.ID); ok {
		p.Prev = b.place(last)
	} else {
		p.Prev = b.place(service.Place{Kind: service.PlaceBrowse})
	}
	uuid, ok := browser.UUID(id)
	if !ok {
		p.addDir(msgNoBrowserID, b.root())
		return p, nil
	}
	d, err := b.service().RadioBrowserStation(b.ctx, b.rd, uuid)
	switch {
	case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrUpstream):
		if !errors.Is(err, service.ErrNotFound) {
			log.Printf("radioapi: play browser station %q: %s", uuid, service.LogText(err))
		}
		p.addDir(msgBrowseFailed, b.root())
		return p, nil
	case err != nil:
		return Page{}, err
	}
	en := b.entry(d.Entry, playStatus(play))
	p.Self = selfOf(en, play)
	p.add(en)
	return p, nil
}

// notFound is the page of an ID the radio does not know.
func (b *Builder) notFound() Page {
	p := b.page()
	p.Title = "Error"
	p.addDir(msgNoItem, b.root())
	return p
}

// message is a page with one message that links to the root.
func (b *Builder) message(text string) Page {
	p := b.page()
	p.addDir(text, b.root())
	return p
}

// list is the page of a listing of the service: its entries as the legacy app lists them.
func (b *Builder) list(l service.Listing) Page {
	p := b.page()
	p.Self, p.Title, p.Prev = b.place(l.Self), l.Title, b.place(l.Prev)
	for _, e := range l.Entries {
		p.add(b.entry(e, StatusInfo))
	}
	return p
}

// page is an empty page of the request: the root as its URL and the index title, as the legacy pages.
func (b *Builder) page() Page {
	return Page{Text: b.t, Self: b.root(), Title: "Index"}
}

// service returns the service of the core.
func (b *Builder) service() *service.Service {
	return b.core.svc
}

// root is the URL of the root page of the protocol.
func (b *Builder) root() string {
	return b.link(b.format.Prefix)
}

// link is the absolute URL of a path of the host, e.g. "/xml/recent".
func (b *Builder) link(path string) string {
	return b.t.URL(strings.TrimPrefix(path, "/"))
}

// item is the URL of a station or an episode, its details or its play.
func (b *Builder) item(kind Kind, id string, play bool) string {
	return b.link(b.format.Item(kind, id, play))
}

// place is the URL of a page of the tree. A page that is not there (PlaceNone) has no URL.
func (b *Builder) place(pl service.Place) string {
	switch pl.Kind {
	case service.PlaceNone:
		return ""
	case service.PlaceRoot, service.PlaceGUI:
		return b.root()
	case service.PlaceSection:
		if pl.Type == store.KindPodcast {
			return b.link(b.format.Prefix + "/podcasts")
		}
		return b.link(b.format.Prefix + "/stations")
	case service.PlaceCategory:
		path := b.format.Prefix + "/category/" + strconv.Itoa(pl.ID)
		if pl.Type != "" {
			path += "?type=" + pl.Type
		}
		return b.link(path)
	case service.PlacePodcast:
		return b.link(b.format.Prefix + "/podcast/" + strconv.Itoa(pl.ID))
	case service.PlaceRecent:
		return b.link(b.format.Prefix + "/recent")
	case service.PlaceOwnStreams:
		return b.link(b.format.Prefix + "/own-streams")
	case service.PlaceBrowse:
		path := b.format.Prefix + "/radio-browser"
		if pl.By != "" {
			path += "/" + rawURLEncode(pl.By)
		}
		if pl.Term != "" {
			path += "/" + rawURLEncode(pl.Term)
		}
		if pl.Offset > 0 {
			path += "?offset=" + strconv.Itoa(pl.Offset)
		}
		return b.link(path)
	case service.PlaceStation:
		return b.item(KindStation, stationID(pl), false)
	case service.PlaceEpisode:
		return b.item(KindEpisode, fmt.Sprintf("%dX%d", pl.ID, pl.Episode), false)
	}
	return b.root()
}

// stream is the URL an entry plays: a stream of this server with the token of the radio (the stream route, or
// the Nextcloud route for a Nextcloud station), or an outside URL.
func (b *Builder) stream(l service.Link) string {
	if l.StreamID == "" {
		return l.URL
	}
	route := "/utils/stream/"
	if l.Nextcloud {
		route = "/utils/nextcloud/"
	}
	return b.t.withToken(b.t.URL("api/radios/" + strconv.Itoa(l.RadioID) + route + l.StreamID))
}

// entry converts an entry of a listing or a detail to the entry of the page. status tells how much a station
// or an episode is shown.
func (b *Builder) entry(e service.Entry, status Status) Entry {
	switch e.Kind {
	case service.EntryStation:
		id := stationID(e.Place)
		return Entry{Kind: KindStation, Status: status, ID: id, Name: e.Name,
			URL: b.stream(e.Stream), Page: b.item(KindStation, id, false), Play: b.item(KindStation, id, true),
			Desc: e.Desc, Logo: e.Logo, Key: e.Key}
	case service.EntryPodcast:
		return Entry{Kind: KindPodcast, ID: strconv.Itoa(e.Place.ID), Name: e.Name, URL: b.place(e.Place), Key: e.Key}
	case service.EntryEpisode:
		en := Entry{Kind: KindEpisode, Status: status, PodcastID: strconv.Itoa(e.Place.ID), EpisodeID: e.Place.Episode,
			Name: e.Name, Title: e.Title, URL: b.stream(e.Stream), Desc: e.Desc, Logo: e.Logo, Top: e.Unread, Key: e.Key}
		id := en.EpisodeKey()
		en.Page, en.Play = b.item(KindEpisode, id, false), b.item(KindEpisode, id, true)
		return en
	}
	return Entry{Kind: KindDir, Name: e.Name, URL: b.place(e.Place), Last: e.Last, Key: e.Key}
}

// selfOf is the page that a detail shows as its own: its play, or its details.
func selfOf(en Entry, play bool) string {
	if play {
		return en.Play
	}
	return en.Page
}

// playStatus is how much a played station or episode is shown: selected, or selected to play.
func playStatus(play bool) Status {
	if play {
		return StatusPlay
	}
	return StatusFull
}

// stationID is the ID of a station place: its item ID, or the 32 hex ID of a Radio-Browser station.
func stationID(pl service.Place) string {
	if pl.UUID != "" {
		return browser.StationID(pl.UUID)
	}
	return strconv.Itoa(pl.ID)
}

// numberOf reads a decimal ID of a route. Leading zeros are accepted; the text must be digits only.
func numberOf(text string) (int, bool) {
	if !digitsPattern.MatchString(text) {
		return 0, false
	}
	n, err := strconv.Atoi(text)
	return n, err == nil
}
