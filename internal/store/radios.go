package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"unicode"
)

const radioColumns = `id, user_id, mac, r_id, code, radio_token`

// codeAttempts bounds the retries when a random GUI code is already taken.
const codeAttempts = 5

// scanRadio reads one row selected with radioColumns.
func scanRadio(sc interface{ Scan(...any) error }) (Radio, error) {
	var rd Radio
	err := sc.Scan(&rd.ID, &rd.UserID, &rd.MAC, &rd.RID, &rd.Code, &rd.RadioToken)
	return rd, err
}

// radioOne maps a single-row query result to a Radio, or ErrNotFound.
func radioOne(row *sql.Row) (Radio, error) {
	rd, err := scanRadio(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Radio{}, ErrNotFound
	}
	return rd, err
}

// ListRadios returns all radios, or only those of userID if it is not nil, ordered by id.
func (s *Store) ListRadios(ctx context.Context, userID *int) ([]Radio, error) {
	query := `SELECT ` + radioColumns + ` FROM radios`
	var args []any
	if userID != nil {
		query += ` WHERE user_id = ?`
		args = append(args, *userID)
	}
	query += ` ORDER BY id`
	return queryAll(ctx, s.db, query,
		func(r *sql.Rows) (Radio, error) { return scanRadio(r) }, args...)
}

// GetRadio returns the radio with the given id, or ErrNotFound.
func (s *Store) GetRadio(ctx context.Context, id int) (Radio, error) {
	return radioOne(s.db.QueryRowContext(ctx, `SELECT `+radioColumns+` FROM radios WHERE id = ?`, id))
}

// CreateRadio adds a radio with a newly generated GUI code and utility token. Only UserID, MAC and RID of rd are used.
// It returns ErrConflict if the MAC or R-ID is already registered, and ErrInvalid for bad values or an unknown user.
func (s *Store) CreateRadio(ctx context.Context, rd Radio) (Radio, error) {
	if err := validateRadio(rd); err != nil {
		return Radio{}, err
	}
	for attempt := 0; attempt < codeAttempts; attempt++ {
		code := newCode()
		token := newRadioToken()
		res, err := s.db.ExecContext(ctx,
			`INSERT INTO radios (user_id, mac, r_id, code, radio_token) VALUES (?, ?, ?, ?, ?)`,
			rd.UserID, rd.MAC, rd.RID, code, token)
		if isUnique(err) {
			// the error code does not tell the column: retry only if the generated code is the one taken
			taken, cerr := s.codeTaken(ctx, code)
			if cerr != nil {
				return Radio{}, cerr
			}
			if taken {
				continue
			}
		}
		if err != nil {
			return Radio{}, radioError(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return Radio{}, err
		}
		rd.ID = int(id)
		rd.Code = code
		rd.RadioToken = token
		return rd, nil
	}
	return Radio{}, errors.New("create radio: no free GUI code found")
}

// UpdateRadio replaces user, MAC and R-ID of the radio with id. The GUI code does not change.
// A radio without user is unclaimed, so its merge is removed in the same transaction.
// It returns ErrNotFound, ErrConflict or ErrInvalid like CreateRadio.
func (s *Store) UpdateRadio(ctx context.Context, id int, rd Radio) (Radio, error) {
	if err := validateRadio(rd); err != nil {
		return Radio{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Radio{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`UPDATE radios SET user_id = ?, mac = ?, r_id = ? WHERE id = ?`,
		rd.UserID, rd.MAC, rd.RID, id)
	if err != nil {
		return Radio{}, radioError(err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return Radio{}, err
	} else if n == 0 {
		return Radio{}, ErrNotFound
	}
	if rd.UserID == nil {
		if err := clearMerge(ctx, tx, id); err != nil {
			return Radio{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Radio{}, err
	}
	return s.GetRadio(ctx, id)
}

// UnclaimRadio removes the user of the radio with id and the merge of the radio, and renews its utility token,
// so that the links with the old token stop working. Its stations, podcasts, categories and listening state
// stay. It returns ErrNotFound for an unknown radio.
func (s *Store) UnclaimRadio(ctx context.Context, id int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `UPDATE radios SET user_id = NULL, radio_token = ? WHERE id = ?`, newRadioToken(), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	if err := clearMerge(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteRadio removes the radio with id, or returns ErrNotFound.
func (s *Store) DeleteRadio(ctx context.Context, id int) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM radios WHERE id = ?`, id)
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

// ClaimRadio assigns the unclaimed radio with the GUI code to userID. It returns ErrNotFound for an
// unknown code and ErrConflict if the radio already has a user.
func (s *Store) ClaimRadio(ctx context.Context, userID int, code string) (Radio, error) {
	if !codePattern.MatchString(code) {
		return Radio{}, invalidf("code must be a letter followed by 4 to 7 letters or digits")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE radios SET user_id = ? WHERE code = ? AND user_id IS NULL`, userID, code)
	if err != nil {
		return Radio{}, radioError(err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return Radio{}, err
	} else if n == 1 {
		return radioOne(s.db.QueryRowContext(ctx, `SELECT `+radioColumns+` FROM radios WHERE code = ?`, code))
	}

	var known int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM radios WHERE code = ?`, code).Scan(&known); err != nil {
		return Radio{}, err
	}
	if known == 0 {
		return Radio{}, ErrNotFound
	}
	return Radio{}, ErrConflict
}

// validateRadio checks the identifiers of a radio before they reach the database.
func validateRadio(rd Radio) error {
	if rd.MAC != nil && !macPattern.MatchString(*rd.MAC) {
		return invalidf("mac must be 28 to 40 lowercase hex digits")
	}
	if rd.RID != nil && !ridPattern.MatchString(*rd.RID) {
		return invalidf("r_id must be 10 to 20 uppercase letters or digits")
	}
	return nil
}

// radioError maps constraint violations of a radio write to store errors.
func radioError(err error) error {
	switch {
	case isUnique(err):
		return ErrConflict
	case isForeignKey(err):
		return invalidf("user does not exist")
	default:
		return err
	}
}

// codeTaken reports whether a radio has the GUI code.
func (s *Store) codeTaken(ctx context.Context, code string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM radios WHERE code = ?`, code).Scan(&n)
	return n > 0, err
}

// codeLength is the length of a new GUI code. A letter and 7 characters of base32 are about 39 bits, so a code
// cannot be guessed by trying (the legacy 5 characters were 20 bits).
const codeLength = 8

// newCode returns a random GUI code: an upper case letter, then letters and the digits 2 to 7 (the alphabet of
// crypto/rand.Text, which has no 0, 1, O or I to mistake when the code is read from the radio's display).
func newCode() string {
	// the first letter of a random text is a random letter; a text of 26 characters without one is not seen
	first := "A"
	t := rand.Text()
	if i := strings.IndexFunc(t, unicode.IsLetter); i >= 0 {
		first = t[i : i+1]
	}
	return first + rand.Text()[:codeLength-1]
}

// radioTokenPattern is the form of a utility token: 26 characters of the base32 alphabet of crypto/rand.Text.
var radioTokenPattern = regexp.MustCompile(`^[A-Z2-7]{26}$`)

// newRadioToken returns a random utility token of a radio (130 bits, URL safe).
func newRadioToken() string {
	return rand.Text()
}

// RadioByToken returns the radio with the utility token, or ErrNotFound. A malformed token is not looked up.
func (s *Store) RadioByToken(ctx context.Context, token string) (Radio, error) {
	if !radioTokenPattern.MatchString(token) {
		return Radio{}, ErrNotFound
	}
	return radioOne(s.db.QueryRowContext(ctx, `SELECT `+radioColumns+` FROM radios WHERE radio_token = ?`, token))
}
