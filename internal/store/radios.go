package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"

	"kimb-technologies.eu/radio-api/internal/access"
	"kimb-technologies.eu/radio-api/internal/radioid"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
)

const radioColumns = `id, user_id, mac, r_id, code, radio_token, last_seen, allowed_domain`

// codeAttempts bounds the retries when a random GUI code is already taken.
const codeAttempts = 5

// scanRadio reads one row selected with radioColumns.
func scanRadio(sc interface{ Scan(...any) error }) (Radio, error) {
	var (
		rd   Radio
		seen int64
	)
	err := sc.Scan(&rd.ID, &rd.UserID, &rd.MAC, &rd.RID, &rd.Code, &rd.RadioToken, &seen, &rd.AllowedDomain)
	rd.LastSeen = time.Unix(seen, 0)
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
		seen := time.Now().Truncate(time.Second)
		res, err := s.db.ExecContext(ctx,
			`INSERT INTO radios (user_id, mac, r_id, code, radio_token, last_seen) VALUES (?, ?, ?, ?, ?, ?)`,
			rd.UserID, rd.MAC, rd.RID, code, token, seen.Unix())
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
		rd.LastSeen = seen
		return rd, nil
	}
	return Radio{}, errors.New("create radio: no free GUI code found")
}

// UpdateRadio replaces user, MAC and R-ID of the radio with id. The GUI code does not change.
// A change of the user is an unclaim followed by a claim, in the same transaction: the merges of the radio
// and its allowed networks are removed (see releaseRadio) and it gets a new utility token. The same user keeps them.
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

	var old *int
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM radios WHERE id = ?`, id).Scan(&old)
	if errors.Is(err, sql.ErrNoRows) {
		return Radio{}, ErrNotFound
	}
	if err != nil {
		return Radio{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE radios SET user_id = ?, mac = ?, r_id = ? WHERE id = ?`,
		rd.UserID, rd.MAC, rd.RID, id); err != nil {
		return Radio{}, radioError(err)
	}
	sameUser := (old == nil && rd.UserID == nil) || (old != nil && rd.UserID != nil && *old == *rd.UserID)
	if !sameUser {
		if err := releaseRadio(ctx, tx, id); err != nil {
			return Radio{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Radio{}, err
	}
	return s.GetRadio(ctx, id)
}

// maxAllowedEntries is how many entries the allowed networks of a radio can have. A call of the radio may wait for a
// DNS lookup of each.
var maxAllowedEntries = limit.User(10)

// SetAllowedDomain limits the radio with id to the networks of list, in the format of ALLOWED_DOMAIN. nil and "all"
// remove the limit. It returns the value that is stored, ErrInvalid for a wrong list and ErrNotFound for an unknown
// radio.
func (s *Store) SetAllowedDomain(ctx context.Context, id int, list *string) (*string, error) {
	if list != nil {
		normalized, entries, err := access.Normalize(*list)
		if err != nil {
			return nil, invalidf("allowed_domain: %w", err)
		}
		if entries > maxAllowedEntries {
			return nil, invalidf("allowed_domain: at most %d entries are allowed", maxAllowedEntries)
		}
		if list = &normalized; normalized == "all" {
			list = nil
		}
	}
	res, err := s.db.ExecContext(ctx, `UPDATE radios SET allowed_domain = ? WHERE id = ?`, list, id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, ErrNotFound
	}
	return list, nil
}

// UnclaimRadio removes the user of the radio with id, its merges and allowed networks (see releaseRadio), and renews
// its utility token, so that the links with the old token stop working. Its stations, podcasts, categories and listening
// state stay. It returns ErrNotFound for an unknown radio.
func (s *Store) UnclaimRadio(ctx context.Context, id int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `UPDATE radios SET user_id = NULL WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	if err := releaseRadio(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// releaseRadio is the part of an unclaim that does not touch the user: it removes the merge of the radio and
// the merges of other radios into it, and renews its utility token. After a change of the user no radio of the old
// user may show its content, and it shows no content of them. Only an admin can merge radios of different users, and
// does so again if that is wanted.
// The allowed networks are those of the old user. They are removed too, since a radio in another network could not
// show its GUI code to the next user.
func releaseRadio(ctx context.Context, ex execer, id int) error {
	if _, err := ex.ExecContext(ctx,
		`DELETE FROM radio_merges WHERE radio_id = ? OR target_radio_id = ?`, id, id); err != nil {
		return err
	}
	_, err := ex.ExecContext(ctx, `UPDATE radios SET radio_token = ?, allowed_domain = NULL WHERE id = ?`, newRadioToken(), id)
	return err
}

// seenPrecision is how old the last-seen time of a radio may get before a call of the radio writes it again,
// so that not every request of a radio is a write.
const seenPrecision = time.Hour

// touchRadio sets the last-seen time of rd to now, if the stored one is older than seenPrecision.
func (s *Store) touchRadio(ctx context.Context, rd *Radio) error {
	now := time.Now().Truncate(time.Second)
	if now.Sub(rd.LastSeen) < seenPrecision {
		return nil
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE radios SET last_seen = ? WHERE id = ?`, now.Unix(), rd.ID); err != nil {
		return err
	}
	rd.LastSeen = now
	return nil
}

// DeleteUnusedRadios removes the radios that have no user, no categories, no stations or podcasts and no
// radio merged into them, and that have not called the Radio-API since seenBefore. Such a radio holds no
// data of anyone (at most its recently played Radio-Browser stations), and it is registered again with a new
// code when it calls again. It returns the number of radios removed.
func (s *Store) DeleteUnusedRadios(ctx context.Context, seenBefore time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM radios WHERE user_id IS NULL AND last_seen < ?
		AND NOT EXISTS (SELECT 1 FROM items WHERE items.radio_id = radios.id)
		AND NOT EXISTS (SELECT 1 FROM categories WHERE categories.radio_id = radios.id)
		AND NOT EXISTS (SELECT 1 FROM radio_merges WHERE radio_merges.target_radio_id = radios.id)`,
		seenBefore.Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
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
	if rd.MAC != nil && !radioid.ValidMAC(*rd.MAC) {
		return invalidf("mac must be 28 to 40 lowercase hex digits")
	}
	if rd.RID != nil && !radioid.ValidRID(*rd.RID) {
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
// cannot be guessed by trying (the legacy codes, a Z and 4 characters, are about 24 bits).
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
