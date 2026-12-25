package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	buildinfo "kimb-technologies.eu/radio-api"
)

const (
	radioFormatName    = "radio-api-radio-export"
	radioFormatVersion = 1

	// BrowserLatestCategory is the category that an import puts the recently played Radio-Browser stations
	// in, as stations of the radio. They are not imported as last streams: that would need a request to
	// Radio-Browser for each station, to learn its data (see radio_browser_known).
	BrowserLatestCategory = "Radio-Browser latest"
)

// RadioDump is the export of the content of one radio: its stations, podcasts, categories, finished episodes and
// last streams. The radio itself (MAC, R-ID, GUI code, user, radio_token) and its merges are not part of it.
// The IDs only link the entries of one document; an import gives new ones.
type RadioDump struct {
	Format string `json:"format"`
	// AppVersion is only for the user, as in Dump
	AppVersion       string           `json:"app_version"`
	FormatVersion    int              `json:"format_version"`
	ExportedAt       time.Time        `json:"exported_at"`
	Categories       []DumpCategory   `json:"categories"`
	Stations         []DumpStation    `json:"stations"`
	Podcasts         []DumpPodcast    `json:"podcasts"`
	FinishedEpisodes []string         `json:"finished_episodes"`
	LastStreams      []DumpLastStream `json:"last_streams"`
}

// DumpCategory is a category in a RadioDump.
type DumpCategory struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Favorite bool   `json:"favorite"`
}

// DumpStation is a station in a RadioDump. CategoryID is the ID of a DumpCategory of the same document.
type DumpStation struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Logo        string `json:"logo"`
	URL         string `json:"url"`
	Type        string `json:"type"`
	Proxy       bool   `json:"proxy"`
	CategoryID  *int   `json:"category_id"`
}

// DumpPodcast is a podcast in a RadioDump. CategoryID is the ID of a DumpCategory of the same document.
type DumpPodcast struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Logo        string `json:"logo"`
	URL         string `json:"url"`
	Type        string `json:"type"`
	FinalURL    bool   `json:"final_url"`
	Proxy       bool   `json:"proxy"`
	CategoryID  *int   `json:"category_id"`
}

// DumpLastStream is a recently played stream in a RadioDump: a station or podcast of the same document (ItemID),
// or a Radio-Browser station with the data needed to play it (RadioBrowser).
type DumpLastStream struct {
	PlayedAt     int64               `json:"played_at"`
	ItemID       *int                `json:"item_id,omitempty"`
	RadioBrowser *DumpBrowserStation `json:"radio_browser,omitempty"`
}

// DumpBrowserStation is a Radio-Browser station in the last streams of a RadioDump.
type DumpBrowserStation struct {
	UUID string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	Logo string `json:"logo"`
}

// ImportResult counts what an import added to a radio, and lists the entries it skipped.
type ImportResult struct {
	Categories       int
	Stations         int
	Podcasts         int
	FinishedEpisodes int
	LastStreams      int
	// BrowserLatest is the number of Radio-Browser stations added to BrowserLatestCategory; they are not
	// counted in Stations.
	BrowserLatest int
	Warnings      []string
}

// warn adds a warning about a skipped entry.
func (r *ImportResult) warn(format string, args ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, args...))
}

// ExportRadio returns the content of radioID. The caller passes the content radio (see ContentRadioID).
func (s *Store) ExportRadio(ctx context.Context, radioID int) (RadioDump, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return RadioDump{}, err
	}
	defer tx.Rollback()

	if err := requireRadio(ctx, tx, radioID); err != nil {
		return RadioDump{}, err
	}
	d := RadioDump{
		Format:        radioFormatName,
		AppVersion:    buildinfo.Current().Version,
		FormatVersion: radioFormatVersion,
		ExportedAt:    time.Now().UTC().Truncate(time.Second),
		Stations:      []DumpStation{},
		Podcasts:      []DumpPodcast{},
	}
	if d.Categories, err = queryAll(ctx, tx, `SELECT id, name, favorite FROM categories WHERE radio_id = ? ORDER BY id`,
		func(r *sql.Rows) (DumpCategory, error) {
			var c DumpCategory
			err := r.Scan(&c.ID, &c.Name, &c.Favorite)
			return c, err
		}, radioID); err != nil {
		return RadioDump{}, fmt.Errorf("export categories: %w", err)
	}
	items, err := queryAll(ctx, tx, itemColumns+` WHERE radio_id = ? ORDER BY id`, scanItem, radioID)
	if err != nil {
		return RadioDump{}, fmt.Errorf("export items: %w", err)
	}
	for _, it := range items {
		if it.Kind == KindStation {
			d.Stations = append(d.Stations, DumpStation{ID: it.ID, Name: it.Name, Description: it.Description,
				Logo: it.Logo, URL: it.URL, Type: it.Type, Proxy: it.Proxy, CategoryID: it.CategoryID})
		} else {
			d.Podcasts = append(d.Podcasts, DumpPodcast{ID: it.ID, Name: it.Name, Description: it.Description,
				Logo: it.Logo, URL: it.URL, Type: it.Type, FinalURL: it.FinalURL, Proxy: it.Proxy, CategoryID: it.CategoryID})
		}
	}
	if d.FinishedEpisodes, err = queryAll(ctx, tx, `SELECT url FROM finished_episodes WHERE radio_id = ? ORDER BY rowid`,
		func(r *sql.Rows) (string, error) {
			var u string
			err := r.Scan(&u)
			return u, err
		}, radioID); err != nil {
		return RadioDump{}, fmt.Errorf("export finished episodes: %w", err)
	}
	if d.LastStreams, err = queryAll(ctx, tx,
		`SELECT l.played_at, l.item_id, k.uuid, COALESCE(k.name, ''), COALESCE(k.url, ''), COALESCE(k.logo, '')
		 FROM last_streams l LEFT JOIN radio_browser_known k ON k.uuid = l.browser_uuid
		 WHERE l.radio_id = ? ORDER BY l.played_at DESC, l.rowid DESC`,
		func(r *sql.Rows) (DumpLastStream, error) {
			var (
				l    DumpLastStream
				uuid sql.NullString
				b    DumpBrowserStation
			)
			if err := r.Scan(&l.PlayedAt, &l.ItemID, &uuid, &b.Name, &b.URL, &b.Logo); err != nil {
				return l, err
			}
			if uuid.Valid {
				b.UUID = uuid.String
				l.RadioBrowser = &b
			}
			return l, nil
		}, radioID); err != nil {
		return RadioDump{}, fmt.Errorf("export last streams: %w", err)
	}
	return d, nil
}

// ImportRadio reads a RadioDump from r and adds its content to radioID. With replace, the stations, podcasts,
// categories, finished episodes and last streams of the radio are deleted first; the radio itself, its user,
// GUI code, radio_token and the radios merged into it stay. A radio that uses the content of another radio
// (a merge) answers ErrConflict. Entries that are not valid are skipped and listed in the warnings of the result.
// The import runs in one transaction: on an error nothing is changed.
func (s *Store) ImportRadio(ctx context.Context, radioID int, r io.Reader, replace bool) (ImportResult, error) {
	d, leftOut, err := decodeRadioDump(r)
	if err != nil {
		return ImportResult{}, invalidf("import: decode: %w", err)
	}
	if d.Format != radioFormatName {
		return ImportResult{}, invalidf("import: not a %s document (format %q)", radioFormatName, d.Format)
	}
	if d.FormatVersion != radioFormatVersion {
		return ImportResult{}, invalidf("import: unsupported format version %d (supported: %d)", d.FormatVersion, radioFormatVersion)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ImportResult{}, err
	}
	defer tx.Rollback()

	if err := requireRadio(ctx, tx, radioID); err != nil {
		return ImportResult{}, err
	}
	var merged int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM radio_merges WHERE radio_id = ?`, radioID).Scan(&merged); err != nil {
		return ImportResult{}, err
	}
	if merged > 0 {
		return ImportResult{}, ErrConflict
	}
	if replace {
		// items go before categories, so that ON DELETE SET NULL has nothing to do; last streams go with their items
		for _, table := range []string{"last_streams", "finished_episodes", "items", "categories"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE radio_id = ?", radioID); err != nil {
				return ImportResult{}, fmt.Errorf("import: clear %s: %w", table, err)
			}
		}
	}
	res, err := addContent(ctx, tx, radioID, d.content())
	if err != nil {
		return ImportResult{}, err
	}
	res.Warnings = append(res.Warnings, leftOut...)
	if err := tx.Commit(); err != nil {
		return ImportResult{}, err
	}
	return res, nil
}

// decodeRadioDump reads a RadioDump entry by entry, so that a document with millions of entries does not fill the
// memory: of each list, it takes twice as many entries as a radio can have (entries that the radio has already take
// no place), and skips the others. leftOut has a warning for each list with skipped entries.
func decodeRadioDump(r io.Reader) (d RadioDump, leftOut []string, err error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if tok, err := dec.Token(); err != nil {
		return d, nil, err
	} else if tok != json.Delim('{') {
		return d, nil, errors.New("the document must be a JSON object")
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return d, nil, err
		}
		key, skipped := tok.(string), 0 // the key of an object is always a string
		switch key {
		case "format":
			err = dec.Decode(&d.Format)
		case "app_version":
			err = dec.Decode(&d.AppVersion)
		case "format_version":
			err = dec.Decode(&d.FormatVersion)
		case "exported_at":
			err = dec.Decode(&d.ExportedAt)
		case "categories":
			skipped, err = decodeList(dec, &d.Categories, 2*MaxCategories)
		case "stations":
			skipped, err = decodeList(dec, &d.Stations, 2*MaxItems)
		case "podcasts":
			skipped, err = decodeList(dec, &d.Podcasts, 2*MaxItems)
		case "finished_episodes":
			skipped, err = decodeList(dec, &d.FinishedEpisodes, 2*maxFinished)
		case "last_streams":
			skipped, err = decodeList(dec, &d.LastStreams, 2*browserLastMax)
		default:
			err = fmt.Errorf("unknown field %q", key)
		}
		if err != nil {
			return d, nil, err
		}
		if skipped > 0 {
			leftOut = append(leftOut, fmt.Sprintf("%s: too many entries, the last %d are left out", key, skipped))
		}
	}
	if _, err := dec.Token(); err != nil { // the end of the object
		return d, nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return d, nil, errors.New("the document must contain a single JSON object")
	}
	return d, leftOut, nil
}

// decodeList appends the entries of the JSON list that dec is at to list, until list has max entries. It returns the
// number of entries after them, which are read but not kept. A null is an empty list.
func decodeList[T any](dec *json.Decoder, list *[]T, max int) (skipped int, err error) {
	if tok, err := dec.Token(); err != nil || tok == nil {
		return 0, err
	} else if tok != json.Delim('[') {
		return 0, errors.New("a list is expected")
	}
	var skip json.RawMessage
	for dec.More() {
		if len(*list) >= max {
			if err := dec.Decode(&skip); err != nil {
				return 0, err
			}
			skipped++
			continue
		}
		var v T
		if err := dec.Decode(&v); err != nil {
			return 0, err
		}
		*list = append(*list, v)
	}
	_, err = dec.Token() // the end of the list
	return skipped, err
}

// content converts the document to the form addContent takes.
func (d RadioDump) content() radioContent {
	var c radioContent
	for _, cat := range d.Categories {
		c.categories = append(c.categories, contentCategory{ref: cat.ID, name: cat.Name, favorite: cat.Favorite})
	}
	for _, st := range d.Stations {
		c.items = append(c.items, contentItem{ref: st.ID, category: st.CategoryID, in: ItemInput{
			Kind: KindStation, Name: st.Name, Description: st.Description, Logo: st.Logo,
			URL: st.URL, Type: st.Type, Proxy: st.Proxy}})
	}
	for _, p := range d.Podcasts {
		c.items = append(c.items, contentItem{ref: p.ID, category: p.CategoryID, in: ItemInput{
			Kind: KindPodcast, Name: p.Name, Description: p.Description, Logo: p.Logo,
			URL: p.URL, Type: p.Type, FinalURL: p.FinalURL, Proxy: p.Proxy}})
	}
	c.finished = d.FinishedEpisodes
	for _, l := range d.LastStreams {
		switch {
		case l.ItemID != nil && l.RadioBrowser == nil:
			c.lastItems = append(c.lastItems, contentLastItem{ref: *l.ItemID, playedAt: l.PlayedAt})
		case l.RadioBrowser != nil && l.ItemID == nil:
			c.browserLatest = append(c.browserLatest, contentBrowser{
				name: l.RadioBrowser.Name, url: l.RadioBrowser.URL, logo: l.RadioBrowser.Logo})
		default:
			c.badLastStreams++
		}
	}
	return c
}

// radioContent is the content of one radio to add, from a RadioDump or a legacy export. The refs link the
// entries to each other; they are not the IDs the entries get.
type radioContent struct {
	categories []contentCategory
	items      []contentItem
	// finished are the URLs of the finished episodes.
	finished []string
	// lastItems are the last streams of the items.
	lastItems []contentLastItem
	// browserLatest are the recently played Radio-Browser stations, newest first; they become stations in
	// BrowserLatestCategory.
	browserLatest []contentBrowser
	// badLastStreams counts the last streams that are neither an item nor a Radio-Browser station.
	badLastStreams int
}

type contentCategory struct {
	ref      int
	name     string
	favorite bool
}

type contentItem struct {
	ref int
	// category is the ref of a category, or nil
	category *int
	// in.CategoryID is not used: addContent sets it from category
	in ItemInput
}

type contentLastItem struct {
	ref      int
	playedAt int64
}

type contentBrowser struct {
	name, url, logo string
}

// itemKey identifies an item of a radio for the duplicate check: the same kind, name, URL and category.
func itemKey(kind, name, url string, categoryID *int) string {
	cat := ""
	if categoryID != nil {
		cat = strconv.Itoa(*categoryID)
	}
	return kind + "\x00" + name + "\x00" + url + "\x00" + cat
}

// addContent adds c to radioID in tx. Categories are matched by name with those the radio has. An item with
// the same kind, name, URL and category as one the radio has (or one added before) is not added again; its
// references go to that item. Entries that are not valid, and items and categories above MaxItems and MaxCategories,
// are skipped with a warning. Of the finished episodes, the last maxFinished stay.
func addContent(ctx context.Context, tx *sql.Tx, radioID int, c radioContent) (ImportResult, error) {
	res := ImportResult{Warnings: []string{}}

	// categories, by name
	catByName := map[string]int{}
	cats, err := queryAll(ctx, tx, `SELECT id, radio_id, name, favorite FROM categories WHERE radio_id = ?`, scanCategory, radioID)
	if err != nil {
		return res, err
	}
	for _, cat := range cats {
		catByName[cat.Name] = cat.ID
	}
	category := func(name string, favorite bool) (int, bool, error) {
		if id, ok := catByName[name]; ok {
			return id, false, nil
		}
		if len(catByName) >= MaxCategories {
			return 0, false, errCategoryLimit
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO categories (radio_id, name, favorite) VALUES (?, ?, ?)`, radioID, name, favorite)
		if err != nil {
			return 0, false, err
		}
		id, err := r.LastInsertId()
		if err != nil {
			return 0, false, err
		}
		catByName[name] = int(id)
		return int(id), true, nil
	}
	catByRef := map[int]int{}
	for _, cat := range c.categories {
		name, err := checkCategoryName(cat.name)
		if err != nil {
			res.warn("category %q: %v", cat.name, err)
			continue
		}
		id, created, err := category(name, cat.favorite)
		if errors.Is(err, ErrInvalid) {
			res.warn("category %q: %v", name, err)
			continue
		}
		if err != nil {
			return res, err
		}
		if created {
			res.Categories++
		}
		catByRef[cat.ref] = id
	}

	// items, without duplicates
	itemByKey := map[string]int{}
	items, err := queryAll(ctx, tx, itemColumns+` WHERE radio_id = ?`, scanItem, radioID)
	if err != nil {
		return res, err
	}
	for _, it := range items {
		itemByKey[itemKey(it.Kind, it.Name, it.URL, it.CategoryID)] = it.ID
	}
	count := len(items)
	// add inserts in, unless it is not valid, a duplicate, or above MaxItems; it returns the ID of the item, 0 if skipped
	add := func(in ItemInput) (id int, added bool, err error) {
		if err := validateItem(&in); err != nil {
			return 0, false, err
		}
		key := itemKey(in.Kind, in.Name, in.URL, in.CategoryID)
		if id, ok := itemByKey[key]; ok {
			return id, false, nil
		}
		if count >= MaxItems {
			return 0, false, errItemLimit
		}
		r, err := tx.ExecContext(ctx,
			`INSERT INTO items (radio_id, kind, name, description, logo, url, type, final_url, proxy, category_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			radioID, in.Kind, in.Name, in.Description, in.Logo, in.URL, in.Type, in.FinalURL, in.Proxy, in.CategoryID)
		if err != nil {
			return 0, false, err
		}
		newID, err := r.LastInsertId()
		if err != nil {
			return 0, false, err
		}
		itemByKey[key] = int(newID)
		count++
		return int(newID), true, nil
	}
	itemByRef := map[int]int{}
	for _, it := range c.items {
		in := it.in
		if it.category != nil {
			id, ok := catByRef[*it.category]
			if !ok {
				res.warn("%s %q: unknown category %d, added without category", in.Kind, in.Name, *it.category)
			} else {
				in.CategoryID = &id
			}
		}
		id, added, err := add(in)
		if errors.Is(err, ErrInvalid) {
			res.warn("%s %q: %v", in.Kind, in.Name, err)
			continue
		}
		if err != nil {
			return res, err
		}
		itemByRef[it.ref] = id
		if added && in.Kind == KindStation {
			res.Stations++
		} else if added {
			res.Podcasts++
		}
	}

	// recently played Radio-Browser stations, as stations of a category
	if len(c.browserLatest) > 0 {
		var catRef *int // nil, no category, if the radio can have no more
		catID, created, err := category(BrowserLatestCategory, false)
		switch {
		case errors.Is(err, ErrInvalid):
			res.warn("category %q: %v", BrowserLatestCategory, err)
		case err != nil:
			return res, err
		default:
			catRef = &catID
		}
		if created {
			res.Categories++
		}
		for _, b := range c.browserLatest {
			_, added, err := add(ItemInput{Kind: KindStation, Name: b.name, Logo: b.logo, URL: b.url, Type: "radio", CategoryID: catRef})
			if errors.Is(err, ErrInvalid) {
				res.warn("Radio-Browser station %q: %v", b.name, err)
				continue
			}
			if err != nil {
				return res, err
			}
			if added {
				res.BrowserLatest++
			}
		}
	}

	// finished episodes
	for _, u := range c.finished {
		if err := checkURL("url", u, true); err != nil {
			res.warn("finished episode %q: %v", u, err)
			continue
		}
		r, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO finished_episodes (radio_id, url) VALUES (?, ?)`, radioID, u)
		if err != nil {
			return res, err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return res, err
		}
		res.FinishedEpisodes += int(n)
	}
	if len(c.finished) > 0 {
		if err := trimFinished(ctx, tx, radioID); err != nil {
			return res, err
		}
		res.FinishedEpisodes = min(res.FinishedEpisodes, maxFinished) // the new ones are the last ones, so they stay
	}

	// last streams of the items; a stream played again keeps the newer time
	for _, l := range c.lastItems {
		id, ok := itemByRef[l.ref]
		if !ok {
			res.warn("last stream: unknown or skipped item %d", l.ref)
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO last_streams (radio_id, item_id, browser_uuid, played_at) VALUES (?, ?, NULL, ?)
			 ON CONFLICT (radio_id, item_id) DO UPDATE SET played_at = max(played_at, excluded.played_at)`,
			radioID, id, l.playedAt); err != nil {
			return res, err
		}
		res.LastStreams++
	}
	if c.badLastStreams > 0 {
		res.warn("%d last streams have neither item_id nor radio_browser, or both", c.badLastStreams)
	}
	if len(c.lastItems) > 0 {
		if err := trimLastStreams(ctx, tx, radioID); err != nil {
			return res, err
		}
	}
	return res, nil
}
