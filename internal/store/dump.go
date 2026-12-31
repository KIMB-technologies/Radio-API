package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"time"

	buildinfo "kimb-technologies.eu/radio-api"
	"kimb-technologies.eu/radio-api/internal/access"
)

const (
	formatName    = "radio-api-export"
	formatVersion = 1
)

var (
	macPattern = regexp.MustCompile(`^[0-9a-f]{28,40}$`)
	ridPattern = regexp.MustCompile(`^[0-9A-Z]{10,20}$`)
	// codePattern is the form of a GUI code: a letter and 4 to 7 letters or digits. New codes have 8 characters
	// (see newCode); the 5 of the legacy app ("Z" and four) stay valid, so that its radios keep their codes.
	codePattern = regexp.MustCompile(`^[A-Za-z][0-9A-Za-z]{4,7}$`)
)

// Dump is the JSON export/import document. Login tokens are not part of it.
type Dump struct {
	Format string `json:"format"`
	// AppVersion is the version of the app that wrote the file, for the user only: an import ignores it, and files
	// of v0.0.1 do not have it.
	AppVersion        string            `json:"app_version"`
	FormatVersion     int               `json:"format_version"`
	SchemaVersion     int               `json:"schema_version"`
	ExportedAt        time.Time         `json:"exported_at"`
	Users             []User            `json:"users"`
	Radios            []Radio           `json:"radios"`
	RadioMerges       []RadioMerge      `json:"radio_merges"`
	Categories        []Category        `json:"categories"`
	Items             []Item            `json:"items"`
	RadioBrowserKnown []BrowserStation  `json:"radio_browser_known"`
	FinishedEpisodes  []FinishedEpisode `json:"finished_episodes"`
	LastStreams       []LastStream      `json:"last_streams"`
}

// User is an account of the web and JSON API.
type User struct {
	ID           int    `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
	IsAdmin      bool   `json:"is_admin"`
}

// Radio is one radio with its identifiers (MAC, R-ID, GUI code) and its utility token, which is not
// exported: an import gives every radio a new one.
type Radio struct {
	ID         int     `json:"id"`
	UserID     *int    `json:"user_id"`
	MAC        *string `json:"mac"`
	RID        *string `json:"r_id"`
	Code       string  `json:"code"`
	RadioToken string  `json:"-"`
	// AllowedDomain lists the networks the radio may call the Radio-API from, in the format of ALLOWED_DOMAIN; nil
	// for no limit. Dumps of older versions do not have it.
	AllowedDomain *string `json:"allowed_domain"`
	// LastSeen is when the radio last called the Radio-API, set on create and import too; not in the dump
	LastSeen time.Time `json:"-"`
}

// RadioMerge makes a radio use the stations and podcasts of another radio.
type RadioMerge struct {
	RadioID       int `json:"radio_id"`
	TargetRadioID int `json:"target_radio_id"`
}

// Category groups the stations or podcasts of one radio.
type Category struct {
	ID       int    `json:"id"`
	RadioID  int    `json:"radio_id"`
	Name     string `json:"name"`
	Favorite bool   `json:"favorite"`
}

// Item is a station or podcast. Its ID is the value a radio requests to play.
type Item struct {
	ID          int    `json:"id"`
	RadioID     int    `json:"radio_id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Logo        string `json:"logo"`
	URL         string `json:"url"`
	Type        string `json:"type"`
	FinalURL    bool   `json:"final_url"`
	Proxy       bool   `json:"proxy"`
	CategoryID  *int   `json:"category_id"`
}

// FinishedEpisode is an episode URL the radio has already finished.
type FinishedEpisode struct {
	RadioID int    `json:"radio_id"`
	URL     string `json:"url"`
}

// BrowserStation is a cached Radio-Browser station.
type BrowserStation struct {
	UUID        string `json:"uuid"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Logo        string `json:"logo"`
	Description string `json:"description"`
	FetchedAt   int64  `json:"fetched_at"`
}

// LastStream is a recently played stream: a local item (ItemID) or a Radio-Browser station (BrowserUUID).
type LastStream struct {
	RadioID     int     `json:"radio_id"`
	ItemID      *int    `json:"item_id"`
	BrowserUUID *string `json:"browser_uuid"`
	PlayedAt    int64   `json:"played_at"`
}

// querier is implemented by *sql.DB and *sql.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Export writes the whole database as an indented JSON document to w.
func (s *Store) Export(ctx context.Context, w io.Writer) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	defer tx.Rollback()

	d := Dump{
		Format:        formatName,
		AppVersion:    buildinfo.Current().Version,
		FormatVersion: formatVersion,
		SchemaVersion: currentSchema,
		ExportedAt:    time.Now().UTC().Truncate(time.Second),
	}
	if d.Users, err = queryAll(ctx, tx, `SELECT id, username, password_hash, is_admin FROM users ORDER BY id`,
		func(r *sql.Rows) (User, error) {
			var u User
			err := r.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.IsAdmin)
			return u, err
		}); err != nil {
		return fmt.Errorf("export users: %w", err)
	}
	if d.Radios, err = queryAll(ctx, tx, `SELECT id, user_id, mac, r_id, code, allowed_domain FROM radios ORDER BY id`,
		func(r *sql.Rows) (Radio, error) {
			var rd Radio
			err := r.Scan(&rd.ID, &rd.UserID, &rd.MAC, &rd.RID, &rd.Code, &rd.AllowedDomain)
			return rd, err
		}); err != nil {
		return fmt.Errorf("export radios: %w", err)
	}
	if d.RadioMerges, err = queryAll(ctx, tx, `SELECT radio_id, target_radio_id FROM radio_merges ORDER BY radio_id`,
		func(r *sql.Rows) (RadioMerge, error) {
			var m RadioMerge
			err := r.Scan(&m.RadioID, &m.TargetRadioID)
			return m, err
		}); err != nil {
		return fmt.Errorf("export radio merges: %w", err)
	}
	if d.Categories, err = queryAll(ctx, tx, `SELECT id, radio_id, name, favorite FROM categories ORDER BY id`,
		func(r *sql.Rows) (Category, error) {
			var c Category
			err := r.Scan(&c.ID, &c.RadioID, &c.Name, &c.Favorite)
			return c, err
		}); err != nil {
		return fmt.Errorf("export categories: %w", err)
	}
	if d.Items, err = queryItems(ctx, tx); err != nil {
		return fmt.Errorf("export items: %w", err)
	}
	if d.RadioBrowserKnown, err = queryAll(ctx, tx,
		`SELECT uuid, name, url, logo, description, fetched_at FROM radio_browser_known ORDER BY uuid`,
		func(r *sql.Rows) (BrowserStation, error) {
			var b BrowserStation
			err := r.Scan(&b.UUID, &b.Name, &b.URL, &b.Logo, &b.Description, &b.FetchedAt)
			return b, err
		}); err != nil {
		return fmt.Errorf("export radio-browser stations: %w", err)
	}
	if d.FinishedEpisodes, err = queryAll(ctx, tx, `SELECT radio_id, url FROM finished_episodes ORDER BY radio_id, rowid`,
		func(r *sql.Rows) (FinishedEpisode, error) {
			var f FinishedEpisode
			err := r.Scan(&f.RadioID, &f.URL)
			return f, err
		}); err != nil {
		return fmt.Errorf("export finished episodes: %w", err)
	}
	if d.LastStreams, err = queryAll(ctx, tx,
		`SELECT radio_id, item_id, browser_uuid, played_at FROM last_streams ORDER BY radio_id, played_at, item_id, browser_uuid`,
		func(r *sql.Rows) (LastStream, error) {
			var l LastStream
			err := r.Scan(&l.RadioID, &l.ItemID, &l.BrowserUUID, &l.PlayedAt)
			return l, err
		}); err != nil {
		return fmt.Errorf("export last streams: %w", err)
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "\t")
	if err := enc.Encode(d); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	return nil
}

// Import reads a JSON document from r and replaces all data in the database with it.
// The import runs in one transaction: on any error the existing data stays unchanged.
func (s *Store) Import(ctx context.Context, r io.Reader) error {
	var d Dump
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return invalidf("import: decode: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalidf("import: document must contain a single JSON object")
	}
	if err := d.validate(); err != nil {
		return invalidf("import: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("import: %w", err)
	}
	defer tx.Rollback()

	// children first, so the foreign keys are satisfied while inserting
	for _, table := range []string{"last_streams", "finished_episodes", "items", "categories", "radio_merges", "radios", "users", "radio_browser_known"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("import: clear %s: %w", table, err)
		}
	}

	for _, u := range d.Users {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO users (id, username, password_hash, is_admin) VALUES (?, ?, ?, ?)`,
			u.ID, u.Username, u.PasswordHash, u.IsAdmin); err != nil {
			return invalidf("import: user %d: %w", u.ID, err)
		}
	}
	for _, rd := range d.Radios {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO radios (id, user_id, mac, r_id, code, radio_token, last_seen, allowed_domain) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			rd.ID, rd.UserID, rd.MAC, rd.RID, rd.Code, newRadioToken(), time.Now().Unix(), rd.AllowedDomain); err != nil {
			return invalidf("import: radio %d: %w", rd.ID, err)
		}
	}
	for _, m := range d.RadioMerges {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO radio_merges (radio_id, target_radio_id) VALUES (?, ?)`, m.RadioID, m.TargetRadioID); err != nil {
			return invalidf("import: merge of radio %d: %w", m.RadioID, err)
		}
	}
	for _, c := range d.Categories {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO categories (id, radio_id, name, favorite) VALUES (?, ?, ?, ?)`, c.ID, c.RadioID, c.Name, c.Favorite); err != nil {
			return invalidf("import: category %d: %w", c.ID, err)
		}
	}
	for _, it := range d.Items {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO items (id, radio_id, kind, name, description, logo, url, type, final_url, proxy, category_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			it.ID, it.RadioID, it.Kind, it.Name, it.Description, it.Logo,
			it.URL, it.Type, it.FinalURL, it.Proxy, it.CategoryID); err != nil {
			return invalidf("import: item %d: %w", it.ID, err)
		}
	}
	for _, b := range d.RadioBrowserKnown {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO radio_browser_known (uuid, name, url, logo, description, fetched_at) VALUES (?, ?, ?, ?, ?, ?)`,
			b.UUID, b.Name, b.URL, b.Logo, b.Description, b.FetchedAt); err != nil {
			return invalidf("import: radio-browser station %s: %w", b.UUID, err)
		}
	}
	for _, f := range d.FinishedEpisodes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO finished_episodes (radio_id, url) VALUES (?, ?)`, f.RadioID, f.URL); err != nil {
			return invalidf("import: finished episode of radio %d: %w", f.RadioID, err)
		}
	}
	for _, l := range d.LastStreams {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO last_streams (radio_id, item_id, browser_uuid, played_at) VALUES (?, ?, ?, ?)`,
			l.RadioID, l.ItemID, l.BrowserUUID, l.PlayedAt); err != nil {
			return invalidf("import: last stream of radio %d: %w", l.RadioID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("import: %w", err)
	}
	return nil
}

// validate checks the document header and the values that the database cannot check by itself.
func (d Dump) validate() error {
	if d.Format != formatName {
		return fmt.Errorf("not a %s document (format %q)", formatName, d.Format)
	}
	if d.FormatVersion != formatVersion {
		return fmt.Errorf("unsupported format version %d (supported: %d)", d.FormatVersion, formatVersion)
	}
	if d.SchemaVersion < minDumpSchema || d.SchemaVersion > currentSchema {
		return fmt.Errorf("schema version %d is not supported (supported: %d to %d)", d.SchemaVersion, minDumpSchema, currentSchema)
	}
	for _, u := range d.Users {
		if u.Username == "" || u.PasswordHash == "" {
			return fmt.Errorf("user %d: username and password hash are required", u.ID)
		}
	}
	for _, rd := range d.Radios {
		if !codePattern.MatchString(rd.Code) {
			return fmt.Errorf("radio %d: invalid code", rd.ID)
		}
		if rd.MAC != nil && !macPattern.MatchString(*rd.MAC) {
			return fmt.Errorf("radio %d: invalid MAC", rd.ID)
		}
		if rd.RID != nil && !ridPattern.MatchString(*rd.RID) {
			return fmt.Errorf("radio %d: invalid RID", rd.ID)
		}
		if rd.AllowedDomain != nil {
			if _, _, err := access.Normalize(*rd.AllowedDomain); err != nil {
				return fmt.Errorf("radio %d: allowed_domain: %w", rd.ID, err)
			}
		}
	}
	for i := range d.Items {
		in := ItemInput{
			Kind:        d.Items[i].Kind,
			Name:        d.Items[i].Name,
			Description: d.Items[i].Description,
			Logo:        d.Items[i].Logo,
			URL:         d.Items[i].URL,
			Type:        d.Items[i].Type,
			FinalURL:    d.Items[i].FinalURL,
			Proxy:       d.Items[i].Proxy,
			CategoryID:  d.Items[i].CategoryID,
		}
		if err := validateItem(&in); err != nil {
			return fmt.Errorf("item %d: %w", d.Items[i].ID, err)
		}
	}
	return nil
}

// queryItems reads the items table, ordered by id.
func queryItems(ctx context.Context, q querier) ([]Item, error) {
	return queryAll(ctx, q,
		`SELECT id, radio_id, kind, name, description, logo, url, type, final_url, proxy, category_id
		 FROM items ORDER BY id`,
		func(r *sql.Rows) (Item, error) {
			var it Item
			err := r.Scan(&it.ID, &it.RadioID, &it.Kind, &it.Name, &it.Description, &it.Logo,
				&it.URL, &it.Type, &it.FinalURL, &it.Proxy, &it.CategoryID)
			return it, err
		})
}

// queryAll runs query and maps every row with scan. It never returns a nil slice.
func queryAll[T any](ctx context.Context, q querier, query string, scan func(*sql.Rows) (T, error), args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
