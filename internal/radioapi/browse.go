package radioapi

import (
	"context"
	"log"
	"net/url"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/browser"
)

// browseLimit is the number of Radio-Browser results of one page (legacy RADIO_BROWSER_LIMIT).
const browseLimit = 50

// browseMenus are the entries of the Radio-Browser start menu.
var browseMenus = []struct{ name, by string }{
	{"Languages", "languages"},
	{"Tags", "tags"},
	{"Countries", "countries"},
	{"Top Click", "topclick"},
	{"Top Vote", "topvote"},
	{"My Last", "last"},
}

// browseLink returns the URL of a Radio-Browser page (legacy browseUrl).
func browseLink(t Text, by, term string, offset int) string {
	link := "radio-browser?by=" + rawURLEncode(by) + "&term=" + rawURLEncode(term)
	if offset > 0 {
		link += "&offset=" + num(offset)
	}
	return t.URL(link)
}

// browseQuery returns the query of a Radio-Browser request. Only an order is sorted in reverse.
func browseQuery(offset int, order string) url.Values {
	q := url.Values{
		"limit":      {num(browseLimit)},
		"hidebroken": {"true"},
		"offset":     {num(offset)},
	}
	if order != "" {
		q.Set("order", order)
		q.Set("reverse", "true")
	}
	return q
}

// browse answers a Radio-Browser request (legacy handleBrowse).
func (c *Core) browse(ctx context.Context, s session, p *Page, by, term string, offset int) error {
	t := p.Text
	p.Self, p.Title = browseLink(t, by, term, offset), "Radio-Browser"

	if by == "none" && term == "none" {
		p.Prev = t.URL("?go=initial")
		for _, m := range browseMenus {
			p.addDir(m.name, browseLink(t, m.by, "none", 0))
		}
		return nil
	}
	c.setLastBrowse(s.key, p.Self)

	switch {
	case term == "none":
		return c.browseMenu(ctx, s, p, by, offset)
	case by == "countries":
		return c.browseStates(ctx, p, term, offset)
	case by == "languages" || by == "tags" || by == "states" || by == "country-all":
		return c.browseStations(ctx, p, by, term, offset)
	}
	p.addDir("Invalid request!", t.URL("?go=initial"))
	return nil
}

// browseMenu lists the languages, tags, countries, top stations or last stations.
func (c *Core) browseMenu(ctx context.Context, s session, p *Page, by string, offset int) error {
	t := p.Text
	p.Prev = browseLink(t, "none", "none", 0)

	switch by {
	case "last":
		return c.browseLast(ctx, s, p)
	case "languages", "tags", "countries", "topclick", "topvote":
	default:
		p.addDir("Invalid request!", t.URL("?go=initial"))
		return nil
	}

	order := ""
	if by == "languages" || by == "tags" {
		order = "stationcount"
	}
	query := browseQuery(offset, order)

	if by == "topclick" || by == "topvote" {
		list, err := c.browser.Stations(ctx, "stations/"+by, query)
		if err != nil {
			p.addDir("Error fetching data from Radio-Browser API!", t.URL("?go=initial"))
			return nil
		}
		for i, st := range list {
			p.add(stationEntry(browser.StationID(st.StationUUID), st.Name, st.URL, StatusInfo, "", "", num(i+1), false))
		}
	} else {
		list, err := c.browser.Entries(ctx, by, query)
		if err != nil {
			p.addDir("Error fetching data from Radio-Browser API!", t.URL("?go=initial"))
			return nil
		}
		for i, en := range list {
			name := en.Name
			if by == "countries" {
				name = en.ISO + " - " + en.Name
			}
			p.add(dirEntry(name, browseLink(t, by, en.Name, 0), false, num(i+1), false))
		}
	}
	paginate(p, by, "none", offset)
	return nil
}

// browseLast lists the stations the radio played last, newest first. It has no pagination.
func (c *Core) browseLast(ctx context.Context, s session, p *Page) error {
	t := p.Text
	list, err := c.store.ListLastStreams(ctx, s.key)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		p.addDir("You do not have last stations.", browseLink(t, "none", "none", 0))
		return nil
	}
	for i, st := range list {
		p.add(stationEntry(browser.StationID(st.UUID), st.Name, st.URL, StatusInfo, "", "", num(i+1), false))
	}
	return nil
}

// browseStates lists the states of a country, with an entry for all states of it.
func (c *Core) browseStates(ctx context.Context, p *Page, country string, offset int) error {
	t := p.Text
	p.Prev = browseLink(t, "countries", "none", 0)
	p.add(dirEntry("All States", browseLink(t, "country-all", country, 0), false, "1", false))

	list, err := c.browser.Entries(ctx, "states/"+rawURLEncode(country)+"/", browseQuery(offset, "stationcount"))
	if err != nil {
		p.addDir("Error fetching data from Radio-Browser API!", t.URL("?go=initial"))
		return nil
	}
	for i, en := range list {
		p.add(dirEntry(en.Name, browseLink(t, "states", en.Name, 0), false, num(i+2), false))
	}
	paginate(p, "countries", country, offset)
	return nil
}

// browseStations lists the stations of a language, tag, state or country.
func (c *Core) browseStations(ctx context.Context, p *Page, by, term string, offset int) error {
	t := p.Text
	p.Prev = browseLink(t, by, "none", 0)
	if by == "country-all" {
		p.Prev = browseLink(t, "countries", term, 0)
	}

	paths := map[string]string{
		"languages":   "stations/bylanguageexact",
		"tags":        "stations/bytagexact",
		"states":      "stations/bystateexact",
		"country-all": "stations/bycountryexact",
	}
	list, err := c.browser.Stations(ctx, paths[by]+"/"+rawURLEncode(term), browseQuery(offset, "clickcount"))
	if err != nil {
		p.addDir("Error fetching data from Radio-Browser API!", t.URL("?go=initial"))
		return nil
	}
	for i, st := range list {
		p.add(stationEntry(browser.StationID(st.StationUUID), st.Name, st.URL, StatusInfo, "", "", num(i+1), false))
	}
	if by == "states" && len(list) > 0 {
		p.Prev = browseLink(t, "countries", list[0].Country, 0)
	}
	paginate(p, by, term, offset)
	return nil
}

// paginate adds the previous link for offsets above zero and the next page entry.
func paginate(p *Page, by, term string, offset int) {
	t := p.Text
	if offset > 0 {
		p.Prev = browseLink(t, by, term, max(0, offset-browseLimit))
	}
	p.add(dirEntry("Next Page", browseLink(t, by, term, offset+browseLimit), true, "", false))
}

// playBrowserStation plays a Radio-Browser station by its station ID and records it as played.
func (c *Core) playBrowserStation(ctx context.Context, s session, p *Page, id string, play bool) error {
	t := p.Text
	if last, ok := c.lastBrowseURL(s.key); ok {
		p.Prev = last
	} else {
		p.Prev = browseLink(t, "none", "none", 0)
	}

	uuid, ok := browser.UUID(id)
	if !ok {
		p.addDir("Unable to find station by ID!", t.URL("?go=initial"))
		return nil
	}
	list, err := c.browser.Stations(ctx, "stations/byuuid", url.Values{"uuids": {uuid}})
	if err != nil || len(list) == 0 {
		p.addDir("Error fetching data from Radio-Browser API!", t.URL("?go=initial"))
		return nil
	}

	st := list[0]
	status := StatusFull
	if play {
		status = StatusPlay
	}
	e := stationEntry(browser.StationID(st.StationUUID), st.Name, st.URL, status, "", "", "", false)
	e.Desc = st.Tags + " - " + st.Country
	e.Logo = st.Favicon
	p.add(e)

	c.browser.Click(uuid)
	now := c.now().Unix()
	if err := c.store.UpsertBrowserStations(ctx, browser.Cache(list[:1], now)); err != nil {
		log.Printf("radioapi: cache browser station %q: %v", uuid, err)
	}
	if err := c.store.AddLastStream(ctx, s.key, browser.StationID(st.StationUUID), now); err != nil {
		log.Printf("radioapi: add last stream %q: %v", uuid, err)
	}
	return nil
}

// setLastBrowse remembers the last Radio-Browser page of a listening state.
func (c *Core) setLastBrowse(key int, link string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastBrowse[key] = link
}

// lastBrowseURL returns the last Radio-Browser page of a listening state.
func (c *Core) lastBrowseURL(key int) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	link, ok := c.lastBrowse[key]
	return link, ok
}

// offsetOf reads a Radio-Browser offset. A value that is not a number gives 0.
func offsetOf(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
