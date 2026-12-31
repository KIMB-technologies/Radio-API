package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"kimb-technologies.eu/radio-api/internal/radioid"
)

// The export of the legacy PHP app ("Import & Export" in its GUI, legacy/php/classes/ImExport.php) is one JSON
// object with the files of its data directory as keys:
//   - table.json: the radios; "ids" maps a radio ID to [mac, code] or [mac, code, rid]. Its "macs", "rids" and
//     "codes" are lookups that merges change, so only "ids" is read.
//   - radios_<id>.json and podcasts_<id>.json: the stations and podcasts of a radio, a list of
//     {name, url, logo, desc, type, category, proxy, finalurl}.
//   - unread.json: per radio ID the URLs of the episodes already started (the ones the radio shows without "*").
//   - radiobrowser.json: per radio ID the recently played Radio-Browser stations, {uuid: {name, url, time}}.
//   - env.json, __version__, __date__: not used.
//
// PHP writes an empty object as [], so every object may also come as a list.

// legacyListKey matches the keys of the station and podcast lists.
var legacyListKey = regexp.MustCompile(`^(radio|podcast)s_([0-9]{1,4})\.json$`)

// legacyOldUnread is the prefix "<podcast id>-" of old unread keys, which the legacy app removes on load.
var legacyOldUnread = regexp.MustCompile(`^\d+-`)

// legacyNoURL is what the legacy app saves for an empty or invalid URL (Inner::filterURL), so every station saved
// without a logo has it as logo.
const legacyNoURL = "invalid"

// legacyNoText is what the legacy app saves for an empty text (Inner::filterName), so every station saved without
// a description has it as desc.
const legacyNoText = "empty"

// legacyItem is an entry of radios_<id>.json or podcasts_<id>.json.
type legacyItem struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Logo     string `json:"logo"`
	Desc     string `json:"desc"`
	Type     string `json:"type"`
	Category string `json:"category"`
	Proxy    bool   `json:"proxy"`
	FinalURL bool   `json:"finalurl"`
}

// legacyBrowser is a recently played Radio-Browser station in radiobrowser.json.
type legacyBrowser struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Time int64  `json:"time"`
}

// legacyRadio is one radio of the legacy export with its content.
type legacyRadio struct {
	id int
	// mac and rid are nil if the export has none or one that is not valid; code is empty if not valid
	mac      *string
	code     string
	rid      *string
	stations []legacyItem
	podcasts []legacyItem
	unread   []string
	browser  []legacyBrowser
	// warnings are about the identifiers of the radio
	warnings []string
}

// LegacyRadioResult is one radio imported from a legacy export.
type LegacyRadioResult struct {
	// LegacyID is the ID of the radio in the legacy app, ID its ID here.
	LegacyID int
	ID       int
	Code     string
	// CodeChanged is true if another radio here had the legacy GUI code, so the radio got a new one.
	CodeChanged bool
	// Replaced is the number of radios here with the same MAC or R-ID, which were deleted.
	Replaced int
	Imported ImportResult
}

// LegacyResult is the outcome of ImportLegacy.
type LegacyResult struct {
	Radios []LegacyRadioResult
	// Skipped are the legacy IDs of the radios that were not imported: those without stations and podcasts, and
	// those with neither a valid MAC nor a valid R-ID.
	Skipped []int
	// Warnings are about parts of the export that belong to no radio of its table.
	Warnings []string
}

// ImportLegacy imports the radios of an export of the legacy PHP app from r. Each radio with stations or podcasts
// is created with its MAC, R-ID and GUI code and without user, so it can be claimed. A radio here with the same
// MAC or R-ID is deleted first, with its data. A GUI code that another radio here has is replaced by a new one.
// Radios without stations and podcasts are skipped; merges are not imported. The recently played Radio-Browser
// stations become stations in BrowserLatestCategory. The import runs in one transaction.
func (s *Store) ImportLegacy(ctx context.Context, r io.Reader) (LegacyResult, error) {
	radios, warnings, err := parseLegacy(r)
	if err != nil {
		return LegacyResult{}, invalidf("legacy import: %w", err)
	}
	res := LegacyResult{Radios: []LegacyRadioResult{}, Skipped: []int{}, Warnings: warnings}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LegacyResult{}, err
	}
	defer tx.Rollback()

	now := time.Now().Unix()
	for _, lr := range radios {
		if len(lr.stations) == 0 && len(lr.podcasts) == 0 {
			res.Skipped = append(res.Skipped, lr.id)
			continue
		}
		if lr.mac == nil && lr.rid == nil {
			res.Skipped = append(res.Skipped, lr.id)
			res.Warnings = append(res.Warnings, fmt.Sprintf("radio %d: skipped, it has neither a valid MAC nor a valid R-ID", lr.id))
			continue
		}
		out := LegacyRadioResult{LegacyID: lr.id, Code: lr.code}

		del, err := tx.ExecContext(ctx, `DELETE FROM radios WHERE mac = ? OR r_id = ?`, lr.mac, lr.rid)
		if err != nil {
			return LegacyResult{}, fmt.Errorf("legacy import: radio %d: %w", lr.id, err)
		}
		n, err := del.RowsAffected()
		if err != nil {
			return LegacyResult{}, err
		}
		out.Replaced = int(n)

		for attempt := 0; ; attempt++ {
			var taken int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM radios WHERE code = ?`, out.Code).Scan(&taken); err != nil {
				return LegacyResult{}, err
			}
			if taken == 0 && out.Code != "" {
				break
			}
			if attempt == codeAttempts {
				return LegacyResult{}, fmt.Errorf("legacy import: radio %d: no free GUI code found", lr.id)
			}
			out.Code = newCode()
			out.CodeChanged = true
		}

		ins, err := tx.ExecContext(ctx,
			`INSERT INTO radios (user_id, mac, r_id, code, radio_token, last_seen) VALUES (NULL, ?, ?, ?, ?, ?)`,
			lr.mac, lr.rid, out.Code, newRadioToken(), now)
		if err != nil {
			return LegacyResult{}, fmt.Errorf("legacy import: radio %d: %w", lr.id, err)
		}
		id, err := ins.LastInsertId()
		if err != nil {
			return LegacyResult{}, err
		}
		out.ID = int(id)

		if out.Imported, err = addContent(ctx, tx, out.ID, lr.content()); err != nil {
			return LegacyResult{}, fmt.Errorf("legacy import: radio %d: %w", lr.id, err)
		}
		out.Imported.Warnings = append(lr.warnings, out.Imported.Warnings...)
		res.Radios = append(res.Radios, out)
	}

	if err := tx.Commit(); err != nil {
		return LegacyResult{}, err
	}
	return res, nil
}

// content converts the lists of the radio to the form addContent takes. The categories are the names the
// stations and podcasts use; favorites were a setting of the whole legacy app, so none is a favorite.
func (lr legacyRadio) content() radioContent {
	var c radioContent
	catRef := map[string]int{}
	ref := 0
	addItems := func(list []legacyItem, kind string) {
		for _, it := range list {
			ref++
			if it.Logo == legacyNoURL {
				it.Logo = ""
			}
			if it.Desc == legacyNoText {
				it.Desc = ""
			}
			ci := contentItem{ref: ref, in: ItemInput{Kind: kind, Name: it.Name, Description: it.Desc, Logo: it.Logo,
				URL: it.URL, Type: it.Type, FinalURL: it.FinalURL, Proxy: it.Proxy}}
			if name := strings.TrimSpace(it.Category); name != "" {
				cr, ok := catRef[name]
				if !ok {
					cr = len(catRef) + 1
					catRef[name] = cr
					c.categories = append(c.categories, contentCategory{ref: cr, name: name})
				}
				ci.category = &cr
			}
			c.items = append(c.items, ci)
		}
	}
	addItems(lr.stations, KindStation)
	addItems(lr.podcasts, KindPodcast)

	seen := map[string]bool{}
	for _, u := range lr.unread {
		u = legacyOldUnread.ReplaceAllString(u, "")
		if !seen[u] {
			seen[u] = true
			c.finished = append(c.finished, u)
		}
	}

	browser := slices.Clone(lr.browser)
	sort.SliceStable(browser, func(i, j int) bool { return browser[i].Time > browser[j].Time })
	for _, b := range browser {
		c.browserLatest = append(c.browserLatest, contentBrowser{name: b.Name, url: b.URL})
	}
	return c
}

// parseLegacy reads a legacy export. It returns the radios of its table, sorted by legacy ID, and warnings about
// lists that belong to no radio of the table.
func parseLegacy(r io.Reader) ([]legacyRadio, []string, error) {
	var doc map[string]json.RawMessage
	dec := json.NewDecoder(r)
	if err := dec.Decode(&doc); err != nil {
		return nil, nil, fmt.Errorf("decode: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, nil, fmt.Errorf("document must contain a single JSON object")
	}
	tableRaw, ok := doc["table.json"]
	if !ok {
		return nil, nil, fmt.Errorf("table.json is missing, this is not an export of the legacy app")
	}

	var table struct {
		IDs json.RawMessage `json:"ids"`
	}
	if err := json.Unmarshal(tableRaw, &table); err != nil {
		return nil, nil, fmt.Errorf("table.json: %w", err)
	}
	ids, err := phpMap[[]string](table.IDs)
	if err != nil {
		return nil, nil, fmt.Errorf("table.json ids: %w", err)
	}
	byID := map[int]*legacyRadio{}
	// a MAC, R-ID or code used twice would let one radio of the import delete another one
	used := map[string]int{}
	unique := func(id int, what, value string) error {
		if other, ok := used[what+value]; ok {
			return fmt.Errorf("table.json: radios %d and %d have the same %s", min(id, other), max(id, other), what)
		}
		used[what+value] = id
		return nil
	}
	for key, v := range ids {
		id, err := legacyID(key)
		if err != nil {
			return nil, nil, fmt.Errorf("table.json: %w", err)
		}
		if len(v) != 2 && len(v) != 3 {
			return nil, nil, fmt.Errorf("table.json: radio %d: expected [mac, code] or [mac, code, rid]", id)
		}
		// an identifier the radios cannot send is left out (or, for the code, replaced on import), with a warning
		lr := &legacyRadio{id: id, code: v[1]}
		if radioid.ValidMAC(v[0]) {
			lr.mac = &v[0]
		} else {
			lr.warnings = append(lr.warnings, fmt.Sprintf("invalid MAC %q left out", v[0]))
		}
		if len(v) == 3 {
			if radioid.ValidRID(v[2]) {
				lr.rid = &v[2]
			} else {
				lr.warnings = append(lr.warnings, fmt.Sprintf("invalid R-ID %q left out", v[2]))
			}
		}
		if !codePattern.MatchString(lr.code) {
			lr.warnings = append(lr.warnings, fmt.Sprintf("invalid GUI code %q replaced", lr.code))
			lr.code = ""
		}
		for what, value := range map[string]*string{"MAC": lr.mac, "R-ID": lr.rid, "GUI code": &lr.code} {
			if value == nil || *value == "" {
				continue
			}
			if err := unique(id, what, *value); err != nil {
				return nil, nil, err
			}
		}
		byID[id] = lr
	}

	var warnings []string
	radio := func(file string, id int) *legacyRadio {
		lr, ok := byID[id]
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s: radio %d is not in table.json, skipped", file, id))
		}
		return lr
	}

	for key, raw := range doc {
		switch key {
		case "table.json", "env.json", "__version__", "__date__":
			continue
		case "unread.json":
			m, err := phpMap[[]string](raw)
			if err != nil {
				return nil, nil, fmt.Errorf("unread.json: %w", err)
			}
			for k, urls := range m {
				id, err := legacyID(k)
				if err != nil {
					return nil, nil, fmt.Errorf("unread.json: %w", err)
				}
				if lr := radio(key, id); lr != nil && len(urls) > 0 {
					lr.unread = urls
				}
			}
		case "radiobrowser.json":
			m, err := phpMap[json.RawMessage](raw)
			if err != nil {
				return nil, nil, fmt.Errorf("radiobrowser.json: %w", err)
			}
			for k, stationsRaw := range m {
				id, err := legacyID(k)
				if err != nil {
					return nil, nil, fmt.Errorf("radiobrowser.json: %w", err)
				}
				stations, err := phpMap[legacyBrowser](stationsRaw)
				if err != nil {
					return nil, nil, fmt.Errorf("radiobrowser.json: radio %d: %w", id, err)
				}
				if len(stations) == 0 {
					continue
				}
				if lr := radio(key, id); lr != nil {
					// in the order of the UUIDs, so that equal times keep one order; content() sorts by time
					uuids := make([]string, 0, len(stations))
					for u := range stations {
						uuids = append(uuids, u)
					}
					sort.Strings(uuids)
					for _, u := range uuids {
						lr.browser = append(lr.browser, stations[u])
					}
				}
			}
		default:
			m := legacyListKey.FindStringSubmatch(key)
			if m == nil {
				return nil, nil, fmt.Errorf("unknown entry %q", key)
			}
			id, err := legacyID(m[2])
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", key, err)
			}
			var list []legacyItem
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if err := d.Decode(&list); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", key, err)
			}
			if len(list) == 0 {
				continue
			}
			if lr := radio(key, id); lr != nil {
				if m[1] == "radio" {
					lr.stations = list
				} else {
					lr.podcasts = list
				}
			}
		}
	}

	radios := make([]legacyRadio, 0, len(byID))
	for _, lr := range byID {
		radios = append(radios, *lr)
	}
	sort.Slice(radios, func(i, j int) bool { return radios[i].id < radios[j].id })
	sort.Strings(warnings)
	return radios, warnings, nil
}

// legacyID parses a radio ID of the legacy app, 1 to 9999.
func legacyID(s string) (int, error) {
	id, err := strconv.Atoi(s)
	if err != nil || id < 1 || id > 9999 {
		return 0, fmt.Errorf("invalid radio ID %q", s)
	}
	return id, nil
}

// phpMap decodes a JSON object written by PHP into a map. PHP writes an array with the keys 0, 1, ... (and so an
// empty one) as a JSON list, so a list is read with its indexes as keys. null is an empty map.
func phpMap[T any](raw json.RawMessage) (map[string]T, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return map[string]T{}, nil
	}
	if raw[0] == '[' {
		var list []T
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		m := make(map[string]T, len(list))
		for i, v := range list {
			m[strconv.Itoa(i)] = v
		}
		return m, nil
	}
	var m map[string]T
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return m, nil
}
