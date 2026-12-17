package radioapi

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/proxy"
	"kimb-technologies.eu/radio-api/internal/store"
)

// Options are the dependencies of a Core.
type Options struct {
	Store    *store.Store
	Tracker  *playback.Tracker
	Podcasts *podcast.Loader
	Browser  *browser.Client
	Bundle   *i18n.Bundle     // texts of the responses
	Client   *http.Client     // resolves final episode URLs; nil uses http.DefaultClient
	Now      func() time.Time // nil uses time.Now
}

// Core answers the requests of a radio in the legacy protocol. It knows
// nothing about XML or JSON; the format writers of the API packages do that.
type Core struct {
	store    *store.Store
	tracker  *playback.Tracker
	podcasts *podcast.Loader
	browser  *browser.Client
	bundle   *i18n.Bundle
	client   *http.Client
	now      func() time.Time

	mu         sync.Mutex
	lastBrowse map[int]string // last Radio-Browser URL per listening state (not persisted)
}

// New returns a Core with the given dependencies.
func New(o Options) *Core {
	c := &Core{
		store:      o.Store,
		tracker:    o.Tracker,
		podcasts:   o.Podcasts,
		browser:    o.Browser,
		bundle:     o.Bundle,
		client:     o.Client,
		now:        o.Now,
		lastBrowse: map[int]string{},
	}
	if c.client == nil {
		c.client = http.DefaultClient
	}
	if c.now == nil {
		c.now = time.Now
	}
	return c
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
	case req.JSON && req.Path == "":
		return routeIndex
	}
	return routeStart
}

// Serve answers one request of the radio rd. The returned Page is sorted and cut to MaxItems.
func (c *Core) Serve(ctx context.Context, rd store.Radio, req Request) (Page, error) {
	key, err := c.store.ContentRadioID(ctx, rd.ID)
	if err != nil {
		return Page{}, err
	}
	s := session{radio: rd, key: key}
	r := dispatch(req)
	if r != routeToggle {
		c.tracker.Touch(ctx, key, "")
	}

	p := newPage(req.Text)
	q := req.Query
	switch r {
	case routeSearch:
		err = c.search(ctx, s, &p, q.Get("sSearchtype"), q.Get("Search"), q.Has("play"))
	case routeBrowse:
		err = c.browse(ctx, s, &p, q.Get("by"), q.Get("term"), offsetOf(q.Get("offset")))
	case routeToggle:
		c.toggle(ctx, s, &p, q.Get("toggleUnRead"))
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

// session is the radio and its listening state. The key is the content radio ID.
type session struct {
	radio store.Radio
	key   int
}

// mac returns the MAC of the radio, or empty if it has none (legacy uses the radio's MAC).
func (s session) mac() string {
	if s.radio.MAC == nil {
		return ""
	}
	return *s.radio.MAC
}

const (
	tidStation    = 1    // legacy type ID of stations
	tidPodcast    = 3    // legacy type ID of podcasts
	nextcloudType = "nc" // item type of Nextcloud sources, not shown to radios
	maxPerType    = 1000 // legacy positions per type: 0 to 999
	maxCategory   = 200  // longest category name, as in the store
)

var (
	digitsPattern   = regexp.MustCompile(`^\d+$`)
	episodeSearch   = regexp.MustCompile(`^(3\d\d\d)X(\d+)$`)
	stationSearch   = regexp.MustCompile(`^(1|2)\d\d\d$`)
	toggleEpisodeID = regexp.MustCompile(`^(\d+)X(\d+)$`)
)

// listed is one station or podcast of the legacy table of a listening state.
type listed struct {
	id       int // legacy ID: type × 1000 + position
	tid      int // tidStation or tidPodcast
	item     store.Item
	category string // category name, empty for none
}

// catalog is the legacy table of a listening state.
type catalog struct {
	items    []listed
	favorite map[string]bool // category names marked as favorite
}

// loadCatalog reads the stations and podcasts of a listening state. Positions
// are counted over all items of a type, up to the legacy limit.
func (c *Core) loadCatalog(ctx context.Context, key int) (catalog, error) {
	cats, err := c.store.ListCategories(ctx, key)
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
	kinds := []struct {
		kind string
		tid  int
	}{{store.KindStation, tidStation}, {store.KindPodcast, tidPodcast}}
	for _, k := range kinds {
		list, err := c.store.ListItems(ctx, key, k.kind)
		if err != nil {
			return catalog{}, err
		}
		for i, it := range list {
			if i >= maxPerType {
				break
			}
			l := listed{id: k.tid*1000 + i, tid: k.tid, item: it}
			if it.CategoryID != nil {
				l.category = names[*it.CategoryID]
			}
			cg.items = append(cg.items, l)
		}
	}
	return cg, nil
}

// find returns the item with the legacy ID id.
func (cg catalog) find(id int) (listed, bool) {
	for _, l := range cg.items {
		if l.id == id {
			return l, true
		}
	}
	return listed{}, false
}

// list returns the items of a type (0 for any) in a category (nil for any), in table order.
func (cg catalog) list(tid int, cat *string) []listed {
	var out []listed
	for _, l := range cg.items {
		if tid != 0 && l.tid != tid {
			continue
		}
		if cat != nil && l.category != *cat {
			continue
		}
		out = append(out, l)
	}
	return out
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
	cg, err := c.loadCatalog(ctx, s.key)
	if err != nil {
		return err
	}
	t := p.Text
	p.Self, p.Title = t.URL("index?go=initial"), "List"
	p.add(dirEntry("Radio", t.URL("list?tid=1"), false, "", false))
	p.add(dirEntry("Podcast", t.URL("list?tid=3"), false, "", false))
	p.addDir("Radio-Browser", browseLink(t, "none", "none", 0))
	p.add(dirEntry("GUI-Code: "+s.radio.Code, t.URL("?go=initial"), true, "", false))
	for _, name := range cg.categories(0) {
		if cg.favorite[name] {
			p.add(dirEntry(name, t.URL("list?cat="+rawURLEncode(name)), false, "", true))
		}
	}
	return nil
}

// list answers the list views: directories of types and categories, and podcast episodes.
func (c *Core) list(ctx context.Context, s session, p *Page, q url.Values) error {
	cg, err := c.loadCatalog(ctx, s.key)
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
		id, err := strconv.Atoi(q.Get("id"))
		if err != nil {
			p.Prev = t.URL("list?tid=3")
			return nil
		}
		return c.podcastList(ctx, s, p, cg, id)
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

	if tid == nil {
		p.Prev = t.URL("?go=initial")
	} else {
		p.Prev = t.URL("list?tid=" + num(*tid))
	}

	filter := 0
	if tid != nil {
		filter = *tid
	}
	for _, l := range cg.list(filter, cat) {
		switch l.tid {
		case tidStation:
			if e, ok := station(t, s, l, StatusInfo, cg.favorite[l.category]); ok {
				p.add(e)
			}
		case tidPodcast:
			p.add(podcastEntry(l.id, l.item.Name, t.URL("list?tid=3&id="+num(l.id)), "", cg.favorite[l.category]))
		}
	}
}

// podcastList lists the episodes of a podcast, unread ones first.
func (c *Core) podcastList(ctx context.Context, s session, p *Page, cg catalog, id int) error {
	t := p.Text
	l, ok := cg.find(id)
	if !ok || l.tid != tidPodcast {
		p.Prev = t.URL("list?tid=3")
		return nil
	}
	p.Prev = t.URL("list?tid=3" + catParam(l.category))

	feed := c.feed(ctx, l.item)
	finished, err := c.store.FinishedURLs(ctx, s.key)
	if err != nil {
		return err
	}
	for i, e := range feed.Episodes {
		eid := i + 1
		known := finished[e.URL]
		title := e.Title
		if !known {
			title = "*" + title
		}
		link := c.episodeLink(ctx, t, s, l.item, l.id, eid, e.URL, true)
		p.add(episodeEntry(l.id, eid, feed.Title, title, link, e.Description, feed.Logo, !known, StatusInfo))
	}
	p.Self = t.URL("list?tid=3&id=" + num(l.id))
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
		pid, _ := strconv.Atoi(m[1])
		eid, _ := strconv.Atoi(m[2])
		p.Self, p.Title = self, "Play Episode"
		return c.playEpisode(ctx, s, p, pid, eid, play)
	case stationSearch.MatchString(search):
		id, _ := strconv.Atoi(search)
		tid := int(search[0] - '0')
		p.Self, p.Title = self, "Play Stream"
		return c.playItem(ctx, s, p, id, tid, play)
	}
	p.addDir("No item found for this ID!", t.URL("?go=initial"))
	p.Self, p.Title = t.URL("?sSearchtype="+searchType+"&Search=Error"), "Error"
	return nil
}

// playItem shows a station to play.
func (c *Core) playItem(ctx context.Context, s session, p *Page, id, tid int, play bool) error {
	t := p.Text
	cg, err := c.loadCatalog(ctx, s.key)
	if err != nil {
		return err
	}
	l, ok := cg.find(id)
	p.Prev = t.URL("list?tid=" + num(tid) + catParam(l.category))
	if !ok || l.tid != tidStation {
		return nil
	}
	status := StatusFull
	if play {
		status = StatusPlay
	}
	e, ok := station(t, s, l, status, cg.favorite[l.category])
	if !ok {
		return nil
	}
	e.Desc, e.Logo = l.item.Description, l.item.Logo
	p.add(e)
	return nil
}

// playEpisode shows an episode to play and records it as started.
func (c *Core) playEpisode(ctx context.Context, s session, p *Page, pid, eid int, play bool) error {
	t := p.Text
	p.Prev = t.URL("list?tid=3&id=" + num(pid))
	cg, err := c.loadCatalog(ctx, s.key)
	if err != nil {
		return err
	}
	l, ok := cg.find(pid)
	if !ok || l.tid != tidPodcast {
		return nil
	}
	feed := c.feed(ctx, l.item)
	ep, ok := episodeNumber(feed, eid)
	if !ok {
		return nil
	}
	if err := c.tracker.Start(ctx, s.key, ep.URL); err != nil {
		log.Printf("radioapi: start episode %q: %v", ep.URL, err)
	}
	status := StatusFull
	if play {
		status = StatusPlay
	}
	link := c.episodeLink(ctx, t, s, l.item, l.id, eid, ep.URL, false)
	p.add(episodeEntry(l.id, eid, feed.Title, ep.Title, link, ep.Description, feed.Logo, false, status))
	return nil
}

// toggle switches an episode between read and unread and reports the result as a directory.
func (c *Core) toggle(ctx context.Context, s session, p *Page, id string) {
	result := "error"
	if m := toggleEpisodeID.FindStringSubmatch(id); m != nil {
		pid, _ := strconv.Atoi(m[1])
		eid, _ := strconv.Atoi(m[2])
		ok, err := c.toggleEpisode(ctx, s, pid, eid)
		if err != nil {
			log.Printf("radioapi: toggle episode %q: %v", id, err)
		} else if ok {
			result = "ok"
		}
	}
	p.add(dirEntry("TOGGLE-UN-READ-"+result, "", false, "", false))
}

// toggleEpisode flips the finished state of an episode and forgets the started episode.
func (c *Core) toggleEpisode(ctx context.Context, s session, pid, eid int) (bool, error) {
	cg, err := c.loadCatalog(ctx, s.key)
	if err != nil {
		return false, err
	}
	l, ok := cg.find(pid)
	if !ok || l.tid != tidPodcast {
		return false, nil
	}
	ep, ok := episodeNumber(c.feed(ctx, l.item), eid)
	if !ok {
		return false, nil
	}
	finished, err := c.store.IsFinished(ctx, s.key, ep.URL)
	if err != nil {
		return false, err
	}
	if err := c.store.SetFinished(ctx, s.key, ep.URL, !finished); err != nil {
		return false, err
	}
	c.tracker.Forget(s.key)
	return true, nil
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

// station returns the entry of a station, or false for stations a radio does not get (Nextcloud).
func station(t Text, s session, l listed, status Status, fav bool) (Entry, bool) {
	if l.tid != tidStation || l.item.Type == nextcloudType {
		return Entry{}, false
	}
	return stationEntry(num(l.id), l.item.Name, stationURL(t, s, l), status, "", "", "", fav), true
}

// stationURL is the stream URL of a station: stream.php for proxied items, else the item URL.
func stationURL(t Text, s session, l listed) string {
	if l.item.Proxy {
		return t.URL(fmt.Sprintf("stream.php?id=%d&mac=%s", l.id, s.mac()))
	}
	return l.item.URL
}

// episodeLink is the URL a radio plays for an episode. Proxied items go through
// stream.php; items with a final URL are resolved, unless sloppy (list views)
// keeps the raw URL.
func (c *Core) episodeLink(ctx context.Context, t Text, s session, it store.Item, pid, eid int, rawURL string, sloppy bool) string {
	if it.Proxy {
		return t.URL(fmt.Sprintf("stream.php?id=%d&eid=%d&mac=%s", pid, eid, s.mac()))
	}
	if it.FinalURL && !sloppy {
		final, err := proxy.FinalURL(ctx, c.client, rawURL)
		if err != nil {
			log.Printf("radioapi: resolve episode %q: %v", rawURL, err)
			return rawURL
		}
		return final
	}
	return rawURL
}

// feed loads the podcast source of an item. A failed load gives an empty feed.
func (c *Core) feed(ctx context.Context, it store.Item) podcast.Feed {
	kind := podcast.KindFeed
	if it.Type == nextcloudType {
		kind = podcast.KindNextcloud
	}
	f, err := c.podcasts.Load(ctx, it.URL, kind)
	if err != nil {
		log.Printf("radioapi: load podcast %q: %v", it.URL, err)
		return podcast.Feed{}
	}
	return f
}

// episodeNumber returns the episode with the 1-based number eid.
func episodeNumber(f podcast.Feed, eid int) (podcast.Episode, bool) {
	if eid < 1 || eid > len(f.Episodes) {
		return podcast.Episode{}, false
	}
	return f.Episodes[eid-1], true
}
