package radioapi

import (
	"context"
	"errors"
	"log"
	"net/url"
	"regexp"
	"strconv"
	"unicode/utf8"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// Options are the dependencies of a Core.
type Options struct {
	Service *service.Service // all radio tasks; shared with the other adapters
	Bundle  *i18n.Bundle     // texts of the responses
}

// Core answers the requests of a radio in the legacy protocol. It maps the views of the service to the legacy
// pages: the URLs, the page titles and the previous pages of the legacy app, and its messages. It knows
// nothing about XML or JSON (the format writers of the API packages do that), and nothing about the database
// or the network (the service does that).
type Core struct {
	svc         *service.Service
	bundle      *i18n.Bundle
	lastBrowses lastBrowses // the last Radio-Browser page per radio (not persisted)
}

// New returns a Core with the given dependencies.
func New(o Options) *Core {
	return &Core{svc: o.Service, bundle: o.Bundle}
}

// Request is one request of a radio, as the legacy router reads it.
type Request struct {
	Text  Text
	Path  string     // legacy URI: "" for the start page, "/list", "/radio-browser"
	Query url.Values // legacy GET parameters
	JSON  bool       // JSON API: an empty Path shows the airable index
}

// route is the legacy handler chosen for a request.
type route int

const (
	routeStart route = iota
	routeIndex
	routeList
	routeRecent
	routeSearch
	routeBrowse
)

// dispatch chooses the handler in the order of the legacy router.
func dispatch(req Request) route {
	q := req.Query
	st := q.Get("sSearchtype")
	switch {
	case (st == "3" || st == "5") && !phpEmpty(q.Get("Search")):
		return routeSearch
	case req.Path == "/radio-browser" && !phpEmpty(q.Get("by")) && !phpEmpty(q.Get("term")):
		return routeBrowse
	case req.Path == "/list":
		return routeList
	case req.Path == "/recent":
		return routeRecent
	case req.JSON && req.Path == "":
		return routeIndex
	}
	return routeStart
}

// Legacy type IDs and limits.
const (
	tidStation  = 1   // legacy type ID of stations
	tidStreams  = "2" // legacy type ID of the own streams (STREAM_JSON)
	tidPodcast  = 3   // legacy type ID of podcasts
	maxCategory = 200 // longest category name, as in the store
)

var (
	digitsPattern = regexp.MustCompile(`^\d+$`)
	episodeSearch = regexp.MustCompile(`^(\d+)X(\d+)$`)
)

// Serve answers one request of the radio rd. The returned Page is sorted and cut to MaxItems.
func (c *Core) Serve(ctx context.Context, rd store.Radio, req Request) (Page, error) {
	req.Text.Token = tokenQuery(rd)
	p := newPage(req.Text)
	q := req.Query
	var err error
	switch dispatch(req) {
	case routeSearch:
		err = c.search(ctx, rd, &p, q.Get("sSearchtype"), q.Get("Search"), q.Has("play"))
	case routeBrowse:
		err = c.browse(ctx, rd, &p, q.Get("by"), q.Get("term"), offsetOf(q.Get("offset")))
	case routeRecent:
		err = c.recent(ctx, rd, &p)
	case routeList:
		err = c.list(ctx, rd, &p, q)
	case routeIndex:
		p = indexPage(req.Text)
	default:
		err = c.start(ctx, rd, &p)
	}
	if err != nil {
		return Page{}, err
	}
	p.finish()
	return p, nil
}

// placeURL is the legacy URL of a place of the views. The start page is "?go=initial" here; the start page
// itself names its own URL "index?go=initial" (see start).
func placeURL(t Text, pl service.Place) string {
	switch pl.Kind {
	case service.PlaceRoot, service.PlaceGUI:
		return t.URL("?go=initial")
	case service.PlaceSection:
		if pl.Type == store.KindPodcast {
			return t.URL("list?tid=3")
		}
		return t.URL("list?tid=1")
	case service.PlaceCategory:
		if pl.Type == "" {
			return t.URL("list?cat=" + rawURLEncode(pl.Name))
		}
		return t.URL("list?tid=" + tidOf(pl.Type) + "&cat=" + rawURLEncode(pl.Name))
	case service.PlacePodcast:
		return t.URL("list?tid=3&id=" + strconv.Itoa(pl.ID))
	case service.PlaceRecent:
		return t.URL("recent")
	case service.PlaceOwnStreams:
		return t.URL("list?tid=" + tidStreams)
	case service.PlaceBrowse:
		by, term := pl.By, pl.Term
		if by == "" {
			by = "none"
		}
		if term == "" {
			term = "none"
		}
		return browseLink(t, by, term, pl.Offset)
	}
	return ""
}

// tidOf returns the legacy type ID of a kind of the store.
func tidOf(kind string) string {
	if kind == store.KindPodcast {
		return strconv.Itoa(tidPodcast)
	}
	return strconv.Itoa(tidStation)
}

// kindOf returns the kind of the store for a legacy type ID, empty for none.
func kindOf(tid *int) string {
	switch {
	case tid == nil:
		return ""
	case *tid == tidPodcast:
		return store.KindPodcast
	}
	return store.KindStation
}

// streamURL is the URL a station or an episode plays: a stream of this server with the token of the radio
// (the stream route of /api/radios/{id}/utils, or the Nextcloud route for a Nextcloud station), or an outside URL.
func streamURL(t Text, l service.Link) string {
	if l.StreamID == "" {
		return l.URL
	}
	route := "/utils/stream/"
	if l.Nextcloud {
		route = "/utils/nextcloud/"
	}
	return t.withToken(t.URL("api/radios/" + strconv.Itoa(l.RadioID) + route + l.StreamID))
}

// tokenQuery is the query that gives the utility token of the radio to its links to the stream and logo
// routes. Both XML and JSON radios send no identity to these routes, so the token is their only one there.
func tokenQuery(rd store.Radio) string {
	if rd.RadioToken == "" {
		return ""
	}
	return "radio_token=" + url.QueryEscape(rd.RadioToken)
}

// stationID is the ID of a station place: its item ID, or the 32 hex ID of a Radio-Browser station.
func stationID(pl service.Place) string {
	if pl.UUID != "" {
		return browser.StationID(pl.UUID)
	}
	return strconv.Itoa(pl.ID)
}

// legacyEntry converts an entry of a view to the entry of the legacy page. status tells how much a station
// or an episode is shown.
func legacyEntry(t Text, e service.Entry, status Status) Entry {
	switch e.Kind {
	case service.EntryStation:
		return Entry{Kind: KindStation, Status: status, ID: stationID(e.Place), Name: e.Name,
			URL: streamURL(t, e.Stream), Desc: e.Desc, Logo: e.Logo, Key: e.Key}
	case service.EntryPodcast:
		return Entry{Kind: KindPodcast, ID: strconv.Itoa(e.Place.ID), Name: e.Name, URL: placeURL(t, e.Place), Key: e.Key}
	case service.EntryEpisode:
		return Entry{Kind: KindEpisode, Status: status, PodcastID: strconv.Itoa(e.Place.ID), EpisodeID: e.Place.Episode,
			Name: e.Name, Title: e.Title, URL: streamURL(t, e.Stream), Desc: e.Desc, Logo: e.Logo, Top: e.Unread, Key: e.Key}
	}
	return Entry{Kind: KindDir, Name: e.Name, URL: placeURL(t, e.Place), Last: e.Last, Key: e.Key}
}

// addListing adds the entries of a view, as the legacy page shows them.
func (p *Page) addListing(t Text, l service.Listing, status Status) {
	for _, e := range l.Entries {
		p.add(legacyEntry(t, e, status))
	}
}

// listSelf is the URL of a directory of the list views (legacy: "list?", then the type and the category).
func listSelf(t Text, tid *int, cat *string) string {
	self := "list?"
	if tid != nil {
		self += "&tid=" + strconv.Itoa(*tid)
	}
	if cat != nil {
		self += "&cat=" + rawURLEncode(*cat)
	}
	return t.URL(self)
}

// start is the start page of a radio: the top-level directories.
func (c *Core) start(ctx context.Context, rd store.Radio, p *Page) error {
	l, err := c.svc.Root(ctx, rd)
	if err != nil {
		return err
	}
	t := p.Text
	p.Self, p.Title = t.URL("index?go=initial"), l.Title
	p.addListing(t, l, StatusInfo)
	return nil
}

// recent lists the last streams of the radio, newest first.
func (c *Core) recent(ctx context.Context, rd store.Radio, p *Page) error {
	l, err := c.svc.Recent(ctx, rd)
	if err != nil {
		return err
	}
	t := p.Text
	p.Self, p.Title = t.URL("recent"), l.Title
	p.Prev = placeURL(t, l.Prev)
	if len(l.Entries) == 0 {
		p.addDir("You do not have recent streams.", t.URL("?go=initial"))
		return nil
	}
	p.addListing(t, l, StatusInfo)
	return nil
}

// list answers the list views: directories of types and categories, and podcast episodes.
func (c *Core) list(ctx context.Context, rd store.Radio, p *Page, q url.Values) error {
	t := p.Text

	var tid *int
	tidParam, catValue := q.Get("tid"), q.Get("cat")
	if tidParam == tidStreams && c.svc.OwnStreamsEnabled() {
		return c.ownStreams(ctx, rd, p)
	}
	if n, err := strconv.Atoi(tidParam); err == nil && (n == tidStation || n == tidPodcast) {
		tid = &n
	} else if !(phpEmpty(tidParam) && !phpEmpty(catValue)) {
		// a category alone lists that category over all types
		p.addDir("No item found for this tID or Category!", t.URL("?go=initial"))
	}

	var cat *string
	// category names may hold any characters (store), so any valid name is accepted, not only the legacy [0-9A-Za-z -,]
	if q.Has("cat") && utf8.ValidString(catValue) && utf8.RuneCountInString(catValue) <= maxCategory {
		name := catValue
		cat = &name
	}

	if tid != nil && *tid == tidPodcast && q.Has("id") && digitsPattern.MatchString(q.Get("id")) {
		return c.podcastList(ctx, rd, p, q.Get("id"))
	}
	return c.directory(ctx, rd, p, tid, cat)
}

// ownStreams lists the own streams (legacy list?tid=2). An empty list shows the message of the legacy app.
func (c *Core) ownStreams(ctx context.Context, rd store.Radio, p *Page) error {
	t := p.Text
	l, err := c.svc.OwnStreams(ctx, rd)
	if err != nil {
		return err
	}
	p.Self, p.Title = t.URL("list?tid="+tidStreams), l.Title
	p.Prev = placeURL(t, l.Prev)
	if len(l.Entries) == 0 {
		p.addDir("No Stream Items found or error on JSON parse.", t.URL("?go=initial"))
		return nil
	}
	p.addListing(t, l, StatusInfo)
	return nil
}

// directory lists the categories of a type, then the stations and podcasts, as the legacy app does.
func (c *Core) directory(ctx context.Context, rd store.Radio, p *Page, tid *int, cat *string) error {
	t := p.Text
	var (
		l   service.Listing
		err error
	)
	if cat != nil {
		l, err = c.svc.CategoryNamed(ctx, rd, *cat, kindOf(tid))
	} else {
		l, err = c.svc.Section(ctx, rd, kindOf(tid))
	}
	if err != nil {
		return err
	}
	p.Self, p.Title = listSelf(t, tid, cat), l.Title
	p.Prev = placeURL(t, l.Prev)
	p.addListing(t, l, StatusInfo)
	return nil
}

// podcastList lists the episodes of a podcast, unread ones first. A feed that cannot be loaded gives an
// empty list, as the legacy app did.
func (c *Core) podcastList(ctx context.Context, rd store.Radio, p *Page, idText string) error {
	t := p.Text
	id, err := strconv.Atoi(idText)
	if err != nil {
		p.Prev = t.URL("list?tid=3")
		return nil
	}
	l, err := c.svc.PodcastView(ctx, rd, id)
	switch {
	case errors.Is(err, service.ErrNotFound):
		p.Prev = placeURL(t, l.Prev)
		return nil
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioapi: podcast %d: %v", id, err)
	case err != nil:
		return err
	}
	p.Self, p.Title = placeURL(t, l.Self), l.Title
	p.Prev = placeURL(t, l.Prev)
	for _, e := range l.Entries {
		en := legacyEntry(t, e, StatusInfo)
		if en.Top {
			en.Title = "*" + en.Title
		}
		p.add(en)
	}
	return nil
}

// search plays a station or episode by its ID in the search field.
func (c *Core) search(ctx context.Context, rd store.Radio, p *Page, searchType, search string, play bool) error {
	t := p.Text
	self := t.URL("?sSearchtype=" + searchType + "&Search=" + search)
	switch {
	case browser.IsStationID(search):
		p.Self, p.Title = self, "Play Station"
		return c.playBrowserStation(ctx, rd, p, search, play)
	case episodeSearch.MatchString(search):
		m := episodeSearch.FindStringSubmatch(search)
		if eid, err := strconv.Atoi(m[2]); err == nil {
			p.Self, p.Title = self, "Play Episode"
			return c.playEpisode(ctx, rd, p, m[1], eid, play)
		}
	case digitsPattern.MatchString(search):
		if id, err := strconv.Atoi(search); err == nil {
			d, err := c.svc.Station(ctx, rd, id, play)
			switch {
			case err == nil:
				p.Self, p.Title = self, "Play Stream"
				p.Prev = placeURL(t, d.Prev)
				p.add(legacyEntry(t, d.Entry, playStatus(play)))
				return nil
			case errors.Is(err, service.ErrNotFound):
			default:
				return err
			}
		}
	}
	p.addDir("No item found for this ID!", t.URL("?go=initial"))
	p.Self, p.Title = t.URL("?sSearchtype="+searchType+"&Search=Error"), "Error"
	return nil
}

// playStatus is how much a played station or episode is shown: selected, or selected to play.
func playStatus(play bool) Status {
	if play {
		return StatusPlay
	}
	return StatusFull
}

// playEpisode shows an episode to play and records it as started. The podcast ID is kept as the request
// gave it, as the legacy app does.
func (c *Core) playEpisode(ctx context.Context, rd store.Radio, p *Page, pidText string, eid int, play bool) error {
	t := p.Text
	p.Prev = t.URL("list?tid=3&id=" + pidText)
	id, err := strconv.Atoi(pidText)
	if err != nil {
		return nil
	}
	d, err := c.svc.Episode(ctx, rd, id, eid)
	switch {
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioapi: play episode %s of %d: %v", pidText, eid, err)
		return nil
	case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrInvalid):
		return nil
	case err != nil:
		return err
	}
	if pidText != strconv.Itoa(id) && d.Entry.Stream.StreamID != "" {
		// the stream keeps the podcast ID as the request gave it, as the legacy app does
		d.Entry.Stream.StreamID = pidText + "X" + strconv.Itoa(eid)
	}
	en := legacyEntry(t, d.Entry, playStatus(play))
	en.PodcastID = pidText
	p.add(en)
	return nil
}

// playBrowserStation plays a Radio-Browser station by its station ID and records it as played. Its previous
// page is the last Radio-Browser page of the radio.
func (c *Core) playBrowserStation(ctx context.Context, rd store.Radio, p *Page, id string, play bool) error {
	t := p.Text
	if last, ok := c.lastBrowses.get(rd.ID); ok {
		p.Prev = last
	} else {
		p.Prev = browseLink(t, "none", "none", 0)
	}

	uuid, ok := browser.UUID(id)
	if !ok {
		p.addDir("Unable to find station by ID!", t.URL("?go=initial"))
		return nil
	}
	d, err := c.svc.RadioBrowserStation(ctx, rd, uuid)
	switch {
	case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrUpstream):
		if !errors.Is(err, service.ErrNotFound) {
			log.Printf("radioapi: play browser station %q: %v", uuid, err)
		}
		p.addDir("Error fetching data from Radio-Browser API!", t.URL("?go=initial"))
		return nil
	case err != nil:
		return err
	}
	p.add(legacyEntry(t, d.Entry, playStatus(play)))
	return nil
}

// browse answers a Radio-Browser request (legacy handleBrowse). The lists are the views of the service.
func (c *Core) browse(ctx context.Context, rd store.Radio, p *Page, by, term string, offset int) error {
	t := p.Text
	p.Self, p.Title = browseLink(t, by, term, offset), "Radio-Browser"

	if by == "none" && term == "none" {
		l, err := c.svc.Browse(ctx, "", "", 0)
		if err != nil {
			return err
		}
		p.Prev = placeURL(t, l.Prev)
		p.addListing(t, l, StatusInfo)
		return nil
	}
	c.lastBrowses.set(rd.ID, p.Self)

	l, err := c.svc.Browse(ctx, by, term, offset)
	switch {
	case errors.Is(err, service.ErrInvalid):
		p.Prev = placeURL(t, l.Prev)
		p.addDir("Invalid request!", t.URL("?go=initial"))
		return nil
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioapi: browse %q %q: %v", by, term, err)
		p.Prev = placeURL(t, l.Prev)
		p.addListing(t, l, StatusInfo)
		p.addDir("Error fetching data from Radio-Browser API!", t.URL("?go=initial"))
		return nil
	case err != nil:
		return err
	}
	p.Prev = placeURL(t, l.Prev)
	p.addListing(t, l, StatusInfo)
	return nil
}

// indexPage is the airable index of the JSON API: the two services of a radio.
func indexPage(t Text) Page {
	p := newPage(t)
	p.Self = t.URL("")
	p.Index = true
	radio := Entry{Kind: KindDir, Name: "Radio", URL: t.URL("index"), Key: "dir==Radio", Service: "radio"}
	feed := Entry{Kind: KindDir, Name: "Podcast", URL: t.URL("index"), Key: "dir==Podcast", Service: "feed"}
	p.add(radio)
	p.add(feed)
	return p
}
