package radioapi

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"unicode/utf8"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// Options are the dependencies of a Core.
type Options struct {
	Service *service.Service // all radio tasks; shared with the other adapters
	Bundle  *i18n.Bundle     // texts of the responses
}

// Core answers the requests of a radio in the legacy protocol. It knows
// nothing about XML or JSON; the format writers of the API packages do that,
// and nothing about the database or the network; the service does that.
type Core struct {
	svc    *service.Service
	bundle *i18n.Bundle

	mu         sync.Mutex
	lastBrowse map[int]string // last Radio-Browser URL per radio ID (not persisted)
}

// New returns a Core with the given dependencies.
func New(o Options) *Core {
	return &Core{
		svc:        o.Service,
		bundle:     o.Bundle,
		lastBrowse: map[int]string{},
	}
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
	routeToggle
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
	case !phpEmpty(q.Get("toggleUnRead")):
		return routeToggle
	case req.Path == "/list":
		return routeList
	case req.Path == "/recent":
		return routeRecent
	case req.JSON && req.Path == "":
		return routeIndex
	}
	return routeStart
}

// Serve answers one request of the radio rd. The returned Page is sorted and cut to MaxItems.
func (c *Core) Serve(ctx context.Context, rd store.Radio, req Request) (Page, error) {
	s := session{radio: rd}
	r := dispatch(req)

	p := newPage(req.Text)
	q := req.Query
	var err error
	switch r {
	case routeSearch:
		err = c.search(ctx, s, &p, q.Get("sSearchtype"), q.Get("Search"), q.Has("play"))
	case routeBrowse:
		err = c.browse(ctx, s, &p, q.Get("by"), q.Get("term"), offsetOf(q.Get("offset")))
	case routeToggle:
		c.toggle(ctx, s, &p, q.Get("toggleUnRead"))
	case routeRecent:
		err = c.recent(ctx, s, &p)
	case routeList:
		err = c.list(ctx, s, &p, q)
	case routeIndex:
		p = indexPage(req.Text)
	default:
		err = c.start(ctx, s, &p)
	}
	if err != nil {
		return Page{}, err
	}
	p.finish()
	return p, nil
}

// session is the radio the request is for.
type session struct {
	radio store.Radio
}

// radioParam is the identity parameter of the stream links. Old radios get mac, as the legacy app sent it.
// A JSON radio has no MAC and does not send its Authorization header to audio streams, so its links carry
// rid instead.
func (s session) radioParam() string {
	switch {
	case s.radio.MAC != nil:
		return "&mac=" + *s.radio.MAC
	case s.radio.RID != nil:
		return "&rid=" + *s.radio.RID
	}
	return ""
}

const (
	tidStation  = 1   // legacy type ID of stations
	tidPodcast  = 3   // legacy type ID of podcasts
	maxCategory = 200 // longest category name, as in the store
)

var (
	digitsPattern   = regexp.MustCompile(`^\d+$`)
	episodeSearch   = regexp.MustCompile(`^(\d+)X(\d+)$`)
	toggleEpisodeID = regexp.MustCompile(`^(\d+)X(\d+)$`)
)

// listed is one station or podcast of a radio with its category name.
type listed struct {
	item     store.Item
	category string // category name, empty for none
}

// tid returns the legacy type ID of the item: tidStation or tidPodcast.
func (l listed) tid() int {
	if l.item.Kind == store.KindPodcast {
		return tidPodcast
	}
	return tidStation
}

// catalog is the stations and podcasts of a radio, as the legacy table of a listening state.
type catalog struct {
	items    []listed
	favorite map[string]bool // category names marked as favorite
}

// loadCatalog reads the categories and the stations and podcasts of a radio.
func (c *Core) loadCatalog(ctx context.Context, s session) (catalog, error) {
	cats, err := c.svc.Categories(ctx, s.radio)
	if err != nil {
		return catalog{}, err
	}
	cg := catalog{favorite: map[string]bool{}}
	names := map[int]string{}
	for _, ca := range cats {
		names[ca.ID] = ca.Name
		if ca.Favorite {
			cg.favorite[ca.Name] = true
		}
	}
	items, err := c.svc.Items(ctx, s.radio, "")
	if err != nil {
		return catalog{}, err
	}
	for _, it := range items {
		l := listed{item: it}
		if it.CategoryID != nil {
			l.category = names[*it.CategoryID]
		}
		cg.items = append(cg.items, l)
	}
	return cg, nil
}

// find returns the station or podcast with the ID id.
func (cg catalog) find(id int) (listed, bool) {
	for _, l := range cg.items {
		if l.item.ID == id {
			return l, true
		}
	}
	return listed{}, false
}

// list returns the items of a type (0 for any) in a category (nil for any), in table order.
func (cg catalog) list(tid int, cat *string) []listed {
	var out []listed
	for _, l := range cg.items {
		if tid != 0 && l.tid() != tid {
			continue
		}
		if cat != nil && l.category != *cat {
			continue
		}
		out = append(out, l)
	}
	return out
}

// uncategorized returns the items of a type (0 for any) without a category. The root of a type lists these;
// the items of a category are listed only in that category, as in the legacy listDirectory.
func (cg catalog) uncategorized(tid int) []listed {
	none := ""
	return cg.list(tid, &none)
}

// categories returns the distinct category names of a type (0 for any), in order of first use.
func (cg catalog) categories(tid int) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range cg.list(tid, nil) {
		if l.category == "" || seen[l.category] {
			continue
		}
		seen[l.category] = true
		out = append(out, l.category)
	}
	return out
}

// catParam returns the "&cat=" parameter for a category, or empty for none.
func catParam(cat string) string {
	if cat == "" {
		return ""
	}
	return "&cat=" + rawURLEncode(cat)
}

// start is the start page of a radio: the top-level directories.
func (c *Core) start(ctx context.Context, s session, p *Page) error {
	cg, err := c.loadCatalog(ctx, s)
	if err != nil {
		return err
	}
	t := p.Text
	p.Self, p.Title = t.URL("index?go=initial"), "List"
	p.add(dirEntry("Radio", t.URL("list?tid=1"), false, "", false))
	p.add(dirEntry("Podcast", t.URL("list?tid=3"), false, "", false))
	p.addDir("Recent", t.URL("recent"))
	p.addDir("Radio-Browser", browseLink(t, "none", "none", 0))
	p.add(dirEntry("GUI-Code: "+s.radio.Code, t.URL("?go=initial"), true, "", false))
	for _, name := range cg.categories(0) {
		if cg.favorite[name] {
			p.add(dirEntry(name, t.URL("list?cat="+rawURLEncode(name)), false, "", true))
		}
	}
	return nil
}

// recent lists the last streams of the radio, newest first: a station plays, a podcast opens its episodes and
// a Radio-Browser station plays. The entries keep the recency order.
func (c *Core) recent(ctx context.Context, s session, p *Page) error {
	t := p.Text
	p.Self, p.Title = t.URL("recent"), "Recent"
	p.Prev = t.URL("?go=initial")
	list, err := c.svc.LastStreams(ctx, s.radio)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		p.addDir("You do not have recent streams.", t.URL("?go=initial"))
		return nil
	}
	for i, rs := range list {
		order := fmt.Sprintf("%05d", i+1)
		var e Entry
		switch {
		case rs.Browser != nil:
			e = stationEntry(browser.StationID(rs.Browser.UUID), rs.Browser.Name, rs.Browser.URL, StatusInfo, "", "", order, false)
		case rs.Item.Kind == store.KindPodcast:
			id := num(rs.Item.ID)
			e = podcastEntry(id, rs.Item.Name, t.URL("list?tid=3&id="+id), order, false)
		default:
			e = station(t, s, listed{item: *rs.Item}, StatusInfo, false)
		}
		e.Key = sortKey("re", order, false)
		p.add(e)
	}
	return nil
}

// list answers the list views: directories of types and categories, and podcast episodes.
func (c *Core) list(ctx context.Context, s session, p *Page, q url.Values) error {
	cg, err := c.loadCatalog(ctx, s)
	if err != nil {
		return err
	}
	t := p.Text

	var tid *int
	tidParam, catValue := q.Get("tid"), q.Get("cat")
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
		return c.podcastList(ctx, s, p, cg, q.Get("id"))
	}
	c.directory(s, p, cg, tid, cat)
	return nil
}

// directory lists the categories of a type, then the stations and podcasts.
func (c *Core) directory(s session, p *Page, cg catalog, tid *int, cat *string) {
	t := p.Text
	self := "list?"
	if tid != nil {
		self += "&tid=" + num(*tid)
	}
	if cat != nil {
		self += "&cat=" + rawURLEncode(*cat)
	}
	p.Self, p.Title = t.URL(self), "Categories"

	if cat == nil && tid != nil {
		for _, name := range cg.categories(*tid) {
			p.add(dirEntry(name, t.URL("list?tid="+num(*tid)+"&cat="+rawURLEncode(name)), false, "", cg.favorite[name]))
		}
	}

	// as the legacy listDirectory: a type goes back to the start page, a category goes back to its type
	p.Prev = t.URL("?go=initial")
	if cat != nil && tid != nil {
		p.Prev = t.URL("list?tid=" + num(*tid))
	}

	filter := 0
	if tid != nil {
		filter = *tid
	}
	items := cg.uncategorized(filter)
	if cat != nil {
		items = cg.list(filter, cat)
	}
	for _, l := range items {
		if l.item.Kind == store.KindPodcast {
			id := num(l.item.ID)
			p.add(podcastEntry(id, l.item.Name, t.URL("list?tid=3&id="+id), "", cg.favorite[l.category]))
			continue
		}
		p.add(station(t, s, l, StatusInfo, cg.favorite[l.category]))
	}
}

// podcastFeed returns the feed of the podcast with the ID id. A source that cannot be loaded gives an
// empty feed, as the legacy app did; other errors are returned.
func (c *Core) podcastFeed(ctx context.Context, s session, id int) (podcast.Feed, error) {
	pod, err := c.svc.Podcast(ctx, s.radio, id)
	switch {
	case err == nil:
		return pod.Feed, nil
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioapi: podcast %d: %v", id, err)
		return podcast.Feed{}, nil
	}
	return podcast.Feed{}, err
}

// podcastList lists the episodes of a podcast, unread ones first.
func (c *Core) podcastList(ctx context.Context, s session, p *Page, cg catalog, idText string) error {
	t := p.Text
	id, err := strconv.Atoi(idText)
	l, ok := cg.find(id)
	if err != nil || !ok || l.item.Kind != store.KindPodcast {
		p.Prev = t.URL("list?tid=3")
		return nil
	}
	p.Prev = t.URL("list?tid=3" + catParam(l.category))

	feed, err := c.podcastFeed(ctx, s, id)
	if err != nil {
		return err
	}
	finished, err := c.svc.Finished(ctx, s.radio)
	if err != nil {
		return err
	}
	pid := num(l.item.ID)
	for i, e := range feed.Episodes {
		eid := i + 1
		known := finished[e.URL]
		title := e.Title
		if !known {
			title = "*" + title
		}
		link := c.episodeLink(ctx, t, s, pid, eid, streamOf(l.item, e.URL), true)
		p.add(episodeEntry(pid, eid, feed.Title, title, link, e.Description, feed.Logo, !known, StatusInfo))
	}
	p.Self = t.URL("list?tid=3&id=" + pid)
	p.Title = feed.Title
	return nil
}

// search plays a station or episode by its ID in the search field.
func (c *Core) search(ctx context.Context, s session, p *Page, searchType, search string, play bool) error {
	t := p.Text
	self := t.URL("?sSearchtype=" + searchType + "&Search=" + search)
	switch {
	case browser.IsStationID(search):
		p.Self, p.Title = self, "Play Station"
		return c.playBrowserStation(ctx, s, p, search, play)
	case episodeSearch.MatchString(search):
		m := episodeSearch.FindStringSubmatch(search)
		eid, err := strconv.Atoi(m[2])
		if err != nil {
			break
		}
		p.Self, p.Title = self, "Play Episode"
		return c.playEpisode(ctx, s, p, m[1], eid, play)
	case digitsPattern.MatchString(search):
		if id, err := strconv.Atoi(search); err == nil {
			cg, err := c.loadCatalog(ctx, s)
			if err != nil {
				return err
			}
			if l, ok := cg.find(id); ok && l.item.Kind == store.KindStation {
				p.Self, p.Title = self, "Play Stream"
				// a station that plays is recorded as a last stream; its stream comes from the entry below
				if play {
					if _, _, err := c.svc.PlayItem(ctx, s.radio, id); err != nil && !errors.Is(err, service.ErrUnsupported) {
						return err
					}
				}
				return c.playItem(s, p, l, cg.favorite[l.category], play)
			}
		}
	}
	p.addDir("No item found for this ID!", t.URL("?go=initial"))
	p.Self, p.Title = t.URL("?sSearchtype="+searchType+"&Search=Error"), "Error"
	return nil
}

// playItem shows a station to play.
func (c *Core) playItem(s session, p *Page, l listed, fav, play bool) error {
	t := p.Text
	p.Prev = t.URL("list?tid=" + num(tidStation) + catParam(l.category))
	status := StatusFull
	if play {
		status = StatusPlay
	}
	e := station(t, s, l, status, fav)
	e.Desc, e.Logo = l.item.Description, l.item.Logo
	p.add(e)
	return nil
}

// playEpisode shows an episode to play and records it as started.
func (c *Core) playEpisode(ctx context.Context, s session, p *Page, pid string, eid int, play bool) error {
	t := p.Text
	p.Prev = t.URL("list?tid=3&id=" + pid)
	id, err := strconv.Atoi(pid)
	if err != nil {
		return nil
	}
	playing, err := c.svc.PlayEpisode(ctx, s.radio, id, eid)
	switch {
	case errors.Is(err, service.ErrUpstream):
		log.Printf("radioapi: play episode %s of %s: %v", pid, num(eid), err)
		return nil
	case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrInvalid):
		return nil
	case err != nil:
		return err
	}
	status := StatusFull
	if play {
		status = StatusPlay
	}
	feed := playing.Podcast.Feed
	link := c.episodeLink(ctx, t, s, pid, eid, playing.Stream, false)
	p.add(episodeEntry(pid, eid, feed.Title, playing.Episode.Title, link, playing.Episode.Description, feed.Logo, false, status))
	return nil
}

// toggle switches an episode between read and unread and reports the result as a directory.
func (c *Core) toggle(ctx context.Context, s session, p *Page, id string) {
	result := "error"
	if m := toggleEpisodeID.FindStringSubmatch(id); m != nil {
		pid, errP := strconv.Atoi(m[1])
		eid, errE := strconv.Atoi(m[2])
		if errP == nil && errE == nil {
			err := c.svc.ToggleFinished(ctx, s.radio, pid, eid)
			switch {
			case err == nil:
				result = "ok"
			case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrInvalid):
			default:
				log.Printf("radioapi: toggle episode %q: %v", id, err)
			}
		}
	}
	p.add(dirEntry("TOGGLE-UN-READ-"+result, "", false, "", false))
}

// indexPage is the airable index of the JSON API: the two services of a radio.
func indexPage(t Text) Page {
	p := newPage(t)
	p.Self = t.URL("")
	p.Index = true
	radio := dirEntry("Radio", t.URL("index"), false, "", false)
	radio.Service = "radio"
	feed := dirEntry("Podcast", t.URL("index"), false, "", false)
	feed.Service = "feed"
	p.add(radio)
	p.add(feed)
	return p
}

// station returns the entry of a station with the given status.
func station(t Text, s session, l listed, status Status, fav bool) Entry {
	return stationEntry(num(l.item.ID), l.item.Name, stationURL(t, s, l.item), status, "", "", "", fav)
}

// stationURL is the stream URL of a station: stream.php for proxied items, else the item URL.
func stationURL(t Text, s session, it store.Item) string {
	if it.Proxy {
		return t.URL(fmt.Sprintf("stream.php?id=%d%s", it.ID, s.radioParam()))
	}
	return it.URL
}

// streamOf describes how an episode of the podcast it plays: its URL, proxied or resolved as the podcast says.
func streamOf(it store.Item, episodeURL string) service.Stream {
	return service.Stream{URL: episodeURL, Proxy: it.Proxy, Resolve: it.FinalURL}
}

// episodeLink is the URL a radio plays for an episode. Proxied items go through
// stream.php; items with a final URL are resolved, unless sloppy (list views)
// keeps the raw URL.
func (c *Core) episodeLink(ctx context.Context, t Text, s session, pid string, eid int, st service.Stream, sloppy bool) string {
	if st.Proxy {
		return t.URL(fmt.Sprintf("stream.php?id=%s&eid=%d%s", pid, eid, s.radioParam()))
	}
	if st.Resolve && !sloppy {
		final, err := c.svc.FinalURL(ctx, st.URL)
		if err != nil {
			log.Printf("radioapi: resolve episode %q: %v", st.URL, err)
			return st.URL
		}
		return final
	}
	return st.URL
}
