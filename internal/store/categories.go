package store

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"
)

// dbtx is implemented by *sql.DB and *sql.Tx.
type dbtx interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// requireRadio returns ErrNotFound if no radio has the ID.
func requireRadio(ctx context.Context, q dbtx, radioID int) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM radios WHERE id = ?`, radioID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// checkText returns an invalid-input error if value is too long or, if required, empty.
func checkText(field, value string, max int, required bool) error {
	if required && strings.TrimSpace(value) == "" {
		return invalidf("%s is required", field)
	}
	if utf8.RuneCountInString(value) > max {
		return invalidf("%s is longer than %d characters", field, max)
	}
	return nil
}

// checkCategoryName trims the name and checks it.
func checkCategoryName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if err := checkText("name", name, maxNameLength, true); err != nil {
		return "", err
	}
	return name, nil
}

// scanCategory reads one row selected as "id, radio_id, name, favorite".
func scanCategory(r *sql.Rows) (Category, error) {
	var c Category
	err := r.Scan(&c.ID, &c.RadioID, &c.Name, &c.Favorite)
	return c, err
}

// ListCategories returns the categories of a radio, sorted by name.
func (s *Store) ListCategories(ctx context.Context, radioID int) ([]Category, error) {
	if err := requireRadio(ctx, s.db, radioID); err != nil {
		return nil, err
	}
	return queryAll(ctx, s.db,
		`SELECT id, radio_id, name, favorite FROM categories WHERE radio_id = ? ORDER BY name COLLATE NOCASE`,
		scanCategory, radioID)
}

// CreateCategory adds a category to a radio. The name must be unique per radio.
func (s *Store) CreateCategory(ctx context.Context, radioID int, name string, favorite bool) (Category, error) {
	name, err := checkCategoryName(name)
	if err != nil {
		return Category{}, err
	}
	if err := requireRadio(ctx, s.db, radioID); err != nil {
		return Category{}, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO categories (radio_id, name, favorite) VALUES (?, ?, ?)`, radioID, name, favorite)
	if isUnique(err) {
		return Category{}, ErrConflict
	}
	if err != nil {
		return Category{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Category{}, err
	}
	return Category{ID: int(id), RadioID: radioID, Name: name, Favorite: favorite}, nil
}

// UpdateCategory changes name and favorite flag of a category of the radio.
func (s *Store) UpdateCategory(ctx context.Context, radioID, id int, name string, favorite bool) (Category, error) {
	name, err := checkCategoryName(name)
	if err != nil {
		return Category{}, err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE categories SET name = ?, favorite = ? WHERE id = ? AND radio_id = ?`, name, favorite, id, radioID)
	if isUnique(err) {
		return Category{}, ErrConflict
	}
	if err != nil {
		return Category{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Category{}, err
	} else if n == 0 {
		return Category{}, ErrNotFound
	}
	return Category{ID: id, RadioID: radioID, Name: name, Favorite: favorite}, nil
}

// DeleteCategory removes a category of the radio. Its items become uncategorized.
func (s *Store) DeleteCategory(ctx context.Context, radioID, id int) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM categories WHERE id = ? AND radio_id = ?`, id, radioID)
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

// checkCategory returns an invalid-input error if categoryID is set and not a category of the radio.
func checkCategory(ctx context.Context, q dbtx, radioID int, categoryID *int) error {
	if categoryID == nil {
		return nil
	}
	var n int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM categories WHERE id = ? AND radio_id = ?`, *categoryID, radioID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return invalidf("category does not belong to this radio")
	}
	return nil
}
