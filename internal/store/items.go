package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"kimb-technologies.eu/radio-api/internal/utils/limit"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

const (
	// KindStation and KindPodcast are the kinds of items.
	KindStation = "station"
	KindPodcast = "podcast"

	// MaxNameLength, MaxDescLength and MaxURLLength are the most characters of the fields of an item.
	MaxNameLength = 200
	MaxDescLength = 1000
	MaxURLLength  = 2000
)

// MaxItems is how many stations and podcasts a radio can have together. A radio that has more already keeps
// them, and the import of a whole database is not limited, so that a backup is restored in full.
var MaxItems = limit.User(5000)

// errItemLimit is an ErrInvalid: the radio has MaxItems items.
var errItemLimit = invalidf("a radio can have at most %d stations and podcasts", MaxItems)

// ItemInput holds the editable fields of a station or podcast.
type ItemInput struct {
	Kind        string
	Name        string
	Description string
	Logo        string
	URL         string
	Type        string
	FinalURL    bool
	Proxy       bool
	CategoryID  *int
}

// checkURL returns an invalid-input error unless value is an http or https URL (or empty if not required).
func checkURL(field, value string, required bool) error {
	if value == "" {
		if required {
			return invalidf("%s is required", field)
		}
		return nil
	}
	if len(value) > MaxURLLength {
		return invalidf("%s is longer than %d characters", field, MaxURLLength)
	}
	if !outbound.IsHTTPURL(value) {
		return invalidf("%s must be an http or https URL", field)
	}
	return nil
}

// validateItem checks the input for the kind it has. It trims the text fields first.
func validateItem(in *ItemInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Logo = strings.TrimSpace(in.Logo)
	in.URL = strings.TrimSpace(in.URL)

	switch in.Kind {
	case KindStation:
		if in.Type != "radio" && in.Type != "nc" {
			return invalidf("station type must be radio or nc")
		}
		if in.FinalURL {
			return invalidf("only podcasts can use final_url")
		}
	case KindPodcast:
		if in.Type != "rss" && in.Type != "nc" {
			return invalidf("podcast type must be rss or nc")
		}
	default:
		return invalidf("kind must be station or podcast")
	}

	if err := checkText("name", in.Name, MaxNameLength, true); err != nil {
		return err
	}
	if err := checkText("description", in.Description, MaxDescLength, false); err != nil {
		return err
	}
	if err := checkURL("logo", in.Logo, false); err != nil {
		return err
	}
	return checkURL("url", in.URL, true)
}

// scanItem reads one row selected as itemColumns.
func scanItem(r *sql.Rows) (Item, error) {
	var it Item
	err := r.Scan(&it.ID, &it.RadioID, &it.Kind, &it.Name, &it.Description, &it.Logo,
		&it.URL, &it.Type, &it.FinalURL, &it.Proxy, &it.CategoryID)
	return it, err
}

const (
	itemFields  = `id, radio_id, kind, name, description, logo, url, type, final_url, proxy, category_id`
	itemColumns = `SELECT ` + itemFields + ` FROM items`
)

// insertItem adds a valid item to a radio and returns its ID. A nil id gives it the next free one.
func insertItem(ctx context.Context, ex execer, id *int, radioID int, in ItemInput) (int, error) {
	res, err := ex.ExecContext(ctx, `INSERT INTO items (`+itemFields+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, radioID, in.Kind, in.Name, in.Description, in.Logo, in.URL, in.Type, in.FinalURL, in.Proxy, in.CategoryID)
	if err != nil {
		return 0, err
	}
	newID, err := res.LastInsertId()
	return int(newID), err
}

// queryItem returns the single item matching the query, or ErrNotFound.
func queryItem(ctx context.Context, q dbtx, query string, args ...any) (Item, error) {
	items, err := queryAll(ctx, q, query, scanItem, args...)
	if err != nil {
		return Item{}, err
	}
	if len(items) == 0 {
		return Item{}, ErrNotFound
	}
	return items[0], nil
}

// ListItems returns the items of a radio, optionally only of one kind (empty kind means all), in ID order.
func (s *Store) ListItems(ctx context.Context, radioID int, kind string) ([]Item, error) {
	if err := requireRadio(ctx, s.db, radioID); err != nil {
		return nil, err
	}
	query := itemColumns + ` WHERE radio_id = ?`
	args := []any{radioID}
	if kind != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	return queryAll(ctx, s.db, query+` ORDER BY id`, scanItem, args...)
}

// GetItem returns one item of a radio, or ErrNotFound.
func (s *Store) GetItem(ctx context.Context, radioID, id int) (Item, error) {
	return queryItem(ctx, s.db, itemColumns+` WHERE id = ? AND radio_id = ?`, id, radioID)
}

// CreateItem adds a station or podcast to a radio. A radio with MaxItems items answers ErrInvalid.
func (s *Store) CreateItem(ctx context.Context, radioID int, in ItemInput) (Item, error) {
	if err := validateItem(&in); err != nil {
		return Item{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Item{}, err
	}
	defer tx.Rollback()

	if err := requireRadio(ctx, tx, radioID); err != nil {
		return Item{}, err
	}
	if err := checkCategory(ctx, tx, radioID, in.CategoryID); err != nil {
		return Item{}, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM items WHERE radio_id = ?`, radioID).Scan(&n); err != nil {
		return Item{}, err
	}
	if n >= MaxItems {
		return Item{}, errItemLimit
	}
	id, err := insertItem(ctx, tx, nil, radioID, in)
	if err != nil {
		return Item{}, err
	}
	if err := tx.Commit(); err != nil {
		return Item{}, err
	}
	return s.GetItem(ctx, radioID, id)
}

// UpdateItem replaces the fields of an item of a radio. The kind cannot be changed.
func (s *Store) UpdateItem(ctx context.Context, radioID, id int, in ItemInput) (Item, error) {
	if err := validateItem(&in); err != nil {
		return Item{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Item{}, err
	}
	defer tx.Rollback()

	var kind string
	err = tx.QueryRowContext(ctx, `SELECT kind FROM items WHERE id = ? AND radio_id = ?`, id, radioID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, err
	}
	if kind != in.Kind {
		return Item{}, invalidf("the kind of an item cannot be changed")
	}
	if err := checkCategory(ctx, tx, radioID, in.CategoryID); err != nil {
		return Item{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE items SET name = ?, description = ?, logo = ?, url = ?, type = ?, final_url = ?, proxy = ?, category_id = ?
		 WHERE id = ? AND radio_id = ?`,
		in.Name, in.Description, in.Logo, in.URL, in.Type, in.FinalURL, in.Proxy, in.CategoryID, id, radioID); err != nil {
		return Item{}, err
	}
	if err := tx.Commit(); err != nil {
		return Item{}, err
	}
	return s.GetItem(ctx, radioID, id)
}

// DeleteItem removes an item of a radio.
func (s *Store) DeleteItem(ctx context.Context, radioID, id int) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM items WHERE id = ? AND radio_id = ?`, id, radioID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}
