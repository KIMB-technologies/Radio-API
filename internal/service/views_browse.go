package service

import (
	"context"
	"net/url"

	"kimb-technologies.eu/radio-api/internal/browser"
)

// browseLimit is the number of Radio-Browser results of one page (legacy RADIO_BROWSER_LIMIT).
const browseLimit = 50

// browseMenus are the menus of the Radio-Browser overview.
var browseMenus = []struct{ name, by string }{
	{"Languages", "languages"},
	{"Tags", "tags"},
	{"Countries", "countries"},
	{"Top Click", "topclick"},
	{"Top Vote", "topvote"},
}

// browsePaths are the Radio-Browser paths of the station lists, by the list name.
var browsePaths = map[string]string{
	"languages":   "stations/bylanguageexact",
	"tags":        "stations/bytagexact",
	"states":      "stations/bystateexact",
	"country-all": "stations/bycountryexact",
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

// Browse returns a page of the Radio-Browser views, by the lists of the legacy app: the overview (by and
// term empty), a menu (term empty: languages, tags, countries, topclick or topvote), the states of a
// country (by "countries"), or the stations of a language, tag, state or all stations of a country (by
// "languages", "tags", "states" or "country-all"). Pages are selected with offset. The legacy word "none"
// is the same as empty. A request that matches none of these is ErrInvalid, and an unanswered
// Radio-Browser is ErrUpstream; both come with the previous page.
func (s *Service) Browse(ctx context.Context, by, term string, offset int) (Listing, error) {
	if by == "none" {
		by = ""
	}
	if term == "none" {
		term = ""
	}
	l := Listing{Title: "Radio-Browser", Self: Place{Kind: PlaceBrowse, By: by, Term: term, Offset: offset}}
	if by == "" && term == "" {
		l.Prev = Place{Kind: PlaceRoot}
		for _, m := range browseMenus {
			l.add(dirEntry(m.name, Place{Kind: PlaceBrowse, By: m.by}, false, "", false))
		}
		sortEntries(l.Entries)
		return l, nil
	}
	if term == "" {
		return s.browseMenu(ctx, l, by, offset)
	}
	switch by {
	case "countries":
		return s.browseStates(ctx, l, term, offset)
	case "languages", "tags", "states", "country-all":
		return s.browseStations(ctx, l, by, term, offset)
	}
	return l, fail(ErrInvalid, "invalid Radio-Browser request", nil)
}

// browseMenu lists the languages, tags, countries, top stations or top votes.
func (s *Service) browseMenu(ctx context.Context, l Listing, by string, offset int) (Listing, error) {
	l.Prev = Place{Kind: PlaceBrowse}
	switch by {
	case "languages", "tags", "countries", "topclick", "topvote":
	default:
		return l, fail(ErrInvalid, "invalid Radio-Browser request", nil)
	}
	order := ""
	if by == "languages" || by == "tags" {
		order = "stationcount"
	}
	query := browseQuery(offset, order)

	if by == "topclick" || by == "topvote" {
		list, err := s.BrowserStations(ctx, "stations/"+by, query)
		if err != nil {
			return l, err
		}
		for i, st := range list {
			l.add(stationEntry(st.Name, Place{Kind: PlaceStation, UUID: browser.StationID(st.StationUUID)}, Link{URL: st.URL}, num(i+1), false))
		}
	} else {
		list, err := s.entryList(ctx, by, query)
		if err != nil {
			return l, err
		}
		for i, en := range list {
			name := en.Name
			if by == "countries" {
				name = en.ISO + " - " + en.Name
			}
			l.add(dirEntry(name, Place{Kind: PlaceBrowse, By: by, Term: en.Name}, false, num(i+1), false))
		}
	}
	paginate(&l, by, "", offset)
	sortEntries(l.Entries)
	return l, nil
}

// browseStates lists the states of a country, with an entry for all states of it.
func (s *Service) browseStates(ctx context.Context, l Listing, country string, offset int) (Listing, error) {
	l.Prev = Place{Kind: PlaceBrowse, By: "countries"}
	l.add(dirEntry("All States", Place{Kind: PlaceBrowse, By: "country-all", Term: country}, false, "1", false))

	list, err := s.entryList(ctx, "states/"+rawURLEncode(country)+"/", browseQuery(offset, "stationcount"))
	if err != nil {
		sortEntries(l.Entries)
		return l, err
	}
	for i, en := range list {
		l.add(dirEntry(en.Name, Place{Kind: PlaceBrowse, By: "states", Term: en.Name}, false, num(i+2), false))
	}
	paginate(&l, "countries", country, offset)
	sortEntries(l.Entries)
	return l, nil
}

// browseStations lists the stations of a language, tag, state or country.
func (s *Service) browseStations(ctx context.Context, l Listing, by, term string, offset int) (Listing, error) {
	l.Prev = Place{Kind: PlaceBrowse, By: by}
	if by == "country-all" {
		l.Prev = Place{Kind: PlaceBrowse, By: "countries", Term: term}
	}
	list, err := s.BrowserStations(ctx, browsePaths[by]+"/"+rawURLEncode(term), browseQuery(offset, "clickcount"))
	if err != nil {
		return l, err
	}
	for i, st := range list {
		l.add(stationEntry(st.Name, Place{Kind: PlaceStation, UUID: browser.StationID(st.StationUUID)}, Link{URL: st.URL}, num(i+1), false))
	}
	if by == "states" && len(list) > 0 {
		l.Prev = Place{Kind: PlaceBrowse, By: "countries", Term: list[0].Country}
	}
	paginate(&l, by, term, offset)
	sortEntries(l.Entries)
	return l, nil
}

// paginate sets the previous page of a later page, and adds the entry of the next page.
func paginate(l *Listing, by, term string, offset int) {
	if offset > 0 {
		l.Prev = Place{Kind: PlaceBrowse, By: by, Term: term, Offset: max(0, offset-browseLimit)}
	}
	l.add(dirEntry("Next Page", Place{Kind: PlaceBrowse, By: by, Term: term, Offset: offset + browseLimit}, true, "", false))
}
