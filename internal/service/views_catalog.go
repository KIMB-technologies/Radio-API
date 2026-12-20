package service

import (
	"context"
	"strconv"

	"kimb-technologies.eu/radio-api/internal/store"
)

// listed is a station or podcast of the content radio with the name of its category.
type listed struct {
	item     store.Item
	category string // category name, empty for none
}

// catalog is what the views of a radio are built from: its stations and podcasts, and its categories.
type catalog struct {
	rd       store.Radio
	items    []listed
	ids      map[string]int  // category ID by name
	names    map[int]string  // category name by ID
	favorite map[string]bool // category names marked as favorite
}

// loadCatalog reads the categories and the stations and podcasts of the content radio of rd.
func (s *Service) loadCatalog(ctx context.Context, rd store.Radio) (catalog, error) {
	cats, err := s.Categories(ctx, rd)
	if err != nil {
		return catalog{}, err
	}
	cg := catalog{rd: rd, ids: map[string]int{}, names: map[int]string{}, favorite: map[string]bool{}}
	for _, ca := range cats {
		cg.ids[ca.Name] = ca.ID
		cg.names[ca.ID] = ca.Name
		if ca.Favorite {
			cg.favorite[ca.Name] = true
		}
	}
	items, err := s.Items(ctx, rd, "")
	if err != nil {
		return catalog{}, err
	}
	for _, it := range items {
		l := listed{item: it}
		if it.CategoryID != nil {
			l.category = cg.names[*it.CategoryID]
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

// list returns the items of a kind (empty for both) in a category (nil for any), in table order.
func (cg catalog) list(kind string, cat *string) []listed {
	var out []listed
	for _, l := range cg.items {
		if kind != "" && l.item.Kind != kind {
			continue
		}
		if cat != nil && l.category != *cat {
			continue
		}
		out = append(out, l)
	}
	return out
}

// uncategorized returns the items of a kind (empty for both) without a category.
func (cg catalog) uncategorized(kind string) []listed {
	none := ""
	return cg.list(kind, &none)
}

// categories returns the distinct category names of the items of a kind (empty for both), in order of first use.
func (cg catalog) categories(kind string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range cg.list(kind, nil) {
		if l.category == "" || seen[l.category] {
			continue
		}
		seen[l.category] = true
		out = append(out, l.category)
	}
	return out
}

// entries returns the entries of the items, as the lists of a radio show them.
func (cg catalog) entries(list []listed) []Entry {
	out := make([]Entry, 0, len(list))
	for _, l := range list {
		fav := cg.favorite[l.category]
		if l.item.Kind == store.KindPodcast {
			out = append(out, podcastEntry(l.item.Name, Place{Kind: PlacePodcast, ID: l.item.ID}, "", fav))
			continue
		}
		out = append(out, stationEntry(l.item.Name, Place{Kind: PlaceStation, ID: l.item.ID}, stationLink(cg.rd, l.item), "", fav))
	}
	return out
}

// Root returns the start page of rd: the sections, Recent, the Radio-Browser overview, the own streams (when
// STREAM_JSON is on), the GUI code of the radio and its favorite categories.
func (s *Service) Root(ctx context.Context, rd store.Radio) (Listing, error) {
	cg, err := s.loadCatalog(ctx, rd)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Title: "List", Self: Place{Kind: PlaceRoot}}
	l.add(dirEntry("Radio", Place{Kind: PlaceSection, Type: store.KindStation}, false, "", false))
	l.add(dirEntry("Podcast", Place{Kind: PlaceSection, Type: store.KindPodcast}, false, "", false))
	l.add(dirEntry("Recent", Place{Kind: PlaceRecent}, false, "", false))
	l.add(dirEntry("Radio-Browser", Place{Kind: PlaceBrowse}, false, "", false))
	if s.OwnStreamsEnabled() {
		l.add(dirEntry("Stream", Place{Kind: PlaceOwnStreams}, false, "", false))
	}
	l.add(dirEntry("GUI-Code: "+rd.Code, Place{Kind: PlaceGUI}, true, "", false))
	for _, name := range cg.categories("") {
		if cg.favorite[name] {
			l.add(dirEntry(name, Place{Kind: PlaceCategory, ID: cg.ids[name], Name: name}, false, "", true))
		}
	}
	sortEntries(l.Entries)
	return l, nil
}

// Section returns the stations (kind store.KindStation) or the podcasts (kind store.KindPodcast) of rd
// that have no category, after the categories that hold items of that kind. Its previous page is the
// start page. An empty kind lists the items without a category of both kinds, and no categories, as the
// legacy app does for a list without a type.
func (s *Service) Section(ctx context.Context, rd store.Radio, kind string) (Listing, error) {
	if kind != "" && kind != store.KindStation && kind != store.KindPodcast {
		return Listing{}, fail(ErrInvalid, "kind must be station, podcast or empty", nil)
	}
	cg, err := s.loadCatalog(ctx, rd)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{
		Title: "Categories",
		Self:  Place{Kind: PlaceSection, Type: kind},
		Prev:  Place{Kind: PlaceRoot},
	}
	if kind != "" {
		for _, name := range cg.categories(kind) {
			l.add(dirEntry(name, Place{Kind: PlaceCategory, Type: kind, ID: cg.ids[name], Name: name}, false, "", cg.favorite[name]))
		}
	}
	for _, e := range cg.entries(cg.uncategorized(kind)) {
		l.add(e)
	}
	sortEntries(l.Entries)
	return l, nil
}

// Category returns the items of kind (empty for both kinds) in the category with the ID id of rd. Without
// a kind, the previous page is the start page; with one, it is the section of that kind. An unknown
// category is ErrNotFound.
func (s *Service) Category(ctx context.Context, rd store.Radio, id int, kind string) (Listing, error) {
	cg, err := s.loadCatalog(ctx, rd)
	if err != nil {
		return Listing{}, err
	}
	for name, cid := range cg.ids {
		if cid == id {
			return categoryListing(cg, name, kind), nil
		}
	}
	return Listing{}, fail(ErrNotFound, "category not found", nil)
}

// CategoryNamed is Category for a category name, as the legacy app addresses categories. An unknown name
// lists no items.
func (s *Service) CategoryNamed(ctx context.Context, rd store.Radio, name, kind string) (Listing, error) {
	cg, err := s.loadCatalog(ctx, rd)
	if err != nil {
		return Listing{}, err
	}
	return categoryListing(cg, name, kind), nil
}

// categoryListing lists the items of kind in the category name.
func categoryListing(cg catalog, name, kind string) Listing {
	l := Listing{
		Title: "Categories",
		Self:  Place{Kind: PlaceCategory, Type: kind, ID: cg.ids[name], Name: name},
		Prev:  Place{Kind: PlaceRoot},
	}
	if kind != "" {
		l.Prev = Place{Kind: PlaceSection, Type: kind}
	}
	cat := name
	for _, e := range cg.entries(cg.list(kind, &cat)) {
		l.add(e)
	}
	sortEntries(l.Entries)
	return l
}

// PodcastView returns the episodes of the podcast id of rd, unread ones first. Showing the list reverts a
// started episode of the podcast to unread while its window is open (see playback.Tracker.Listed). The
// previous page is the category of the podcast, or the section of podcasts. A station, or an unknown
// item, is ErrNotFound; a feed that cannot be loaded is ErrUpstream. Both errors come with the listing's
// previous page, so the adapters can show the page as they need.
func (s *Service) PodcastView(ctx context.Context, rd store.Radio, id int) (Listing, error) {
	cg, err := s.loadCatalog(ctx, rd)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Title: "", Self: Place{Kind: PlacePodcast, ID: id}, Prev: Place{Kind: PlaceSection, Type: store.KindPodcast}}
	found, ok := cg.find(id)
	if !ok || found.item.Kind != store.KindPodcast {
		return l, fail(ErrNotFound, "podcast not found", nil)
	}
	if found.category != "" {
		l.Prev = Place{Kind: PlaceCategory, Type: store.KindPodcast, ID: cg.ids[found.category], Name: found.category}
	}
	pod, err := s.Podcast(ctx, rd, id)
	if err != nil {
		return l, err
	}
	l.Title = pod.Feed.Title
	finished, err := s.Finished(ctx, rd)
	if err != nil {
		return l, err
	}
	for i, ep := range pod.Feed.Episodes {
		n := i + 1
		entry := episodeEntry(pod.Feed.Title, Place{Kind: PlaceEpisode, ID: id, Episode: n}, ep.Title, !finished[ep.URL],
			s.episodeLink(ctx, rd, pod.Item, n, ep.URL, false))
		entry.Desc, entry.Logo = ep.Description, s.logo(rd.ID, strconv.Itoa(id), pod.Feed.Logo)
		l.add(entry)
	}
	sortEntries(l.Entries)
	return l, nil
}

// Recent returns the last streams of rd, newest first: its stations and podcasts that were played, and the
// Radio-Browser stations. The order of the entries is the order of the list.
func (s *Service) Recent(ctx context.Context, rd store.Radio) (Listing, error) {
	list, err := s.LastStreams(ctx, rd)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Title: "Recent", Self: Place{Kind: PlaceRecent}, Prev: Place{Kind: PlaceRoot}}
	for i, rs := range list {
		order := zeroPad(i + 1)
		var e Entry
		switch {
		case rs.Browser != nil:
			e = stationEntry(rs.Browser.Name, Place{Kind: PlaceStation, UUID: rs.Browser.UUID}, Link{URL: rs.Browser.URL}, order, false)
		case rs.Item.Kind == store.KindPodcast:
			e = podcastEntry(rs.Item.Name, Place{Kind: PlacePodcast, ID: rs.Item.ID}, order, false)
		default:
			e = stationEntry(rs.Item.Name, Place{Kind: PlaceStation, ID: rs.Item.ID}, stationLink(rd, *rs.Item), order, false)
		}
		e.Key = sortKey("re", order, false)
		l.add(e)
	}
	sortEntries(l.Entries)
	return l, nil
}

// zeroPad formats n with five digits, so that the recent entries sort by their position.
func zeroPad(n int) string {
	s := num(n)
	for len(s) < 5 {
		s = "0" + s
	}
	return s
}
