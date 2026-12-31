package store

import (
	"context"
	"database/sql"
	"errors"

	"kimb-technologies.eu/radio-api/internal/utils/limit"
)

// MergeTarget is the radio whose stations and podcasts another radio uses.
type MergeTarget struct {
	ID   int
	Code string
}

// GetMergeTarget returns the radio whose stations and podcasts radioID uses, or nil if it uses its own.
func (s *Store) GetMergeTarget(ctx context.Context, radioID int) (*MergeTarget, error) {
	if err := requireRadio(ctx, s.db, radioID); err != nil {
		return nil, err
	}
	var t MergeTarget
	err := s.db.QueryRowContext(ctx,
		`SELECT r.id, r.code FROM radio_merges m JOIN radios r ON r.id = m.target_radio_id WHERE m.radio_id = ?`,
		radioID).Scan(&t.ID, &t.Code)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// SetMergeTarget makes radioID use the stations and podcasts of the radio with the GUI code targetCode.
// The target must use its own items, and no other radio may use radioID. If ownerID is not nil, the
// target must belong to that user; a radio of someone else is reported like an unknown code, so that
// its existence is not revealed. Admins pass nil.
func (s *Store) SetMergeTarget(ctx context.Context, radioID int, targetCode string, ownerID *int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := requireRadio(ctx, tx, radioID); err != nil {
		return err
	}
	var (
		targetID    int
		targetOwner *int
	)
	err = tx.QueryRowContext(ctx, `SELECT id, user_id FROM radios WHERE code = ?`, targetCode).Scan(&targetID, &targetOwner)
	if err == nil && ownerID != nil && (targetOwner == nil || *targetOwner != *ownerID) {
		err = sql.ErrNoRows
	}
	if errors.Is(err, sql.ErrNoRows) {
		return invalidf("no radio has the code %s", targetCode)
	}
	if err != nil {
		return err
	}
	if targetID == radioID {
		return invalidf("a radio cannot use its own stations and podcasts as merge target")
	}

	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM radio_merges WHERE radio_id = ?`, targetID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return invalidf("the target radio uses the stations and podcasts of another radio")
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM radio_merges WHERE target_radio_id = ?`, radioID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrConflict
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO radio_merges (radio_id, target_radio_id) VALUES (?, ?)`, radioID, targetID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteMergeTarget makes radioID use its own stations and podcasts again.
func (s *Store) DeleteMergeTarget(ctx context.Context, radioID int) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM radio_merges WHERE radio_id = ?`, radioID)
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

// execer is implemented by *sql.DB and *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// ContentRadioID returns the ID of the radio whose stations, podcasts, finished episodes and last streams
// radioID serves (its merge target, or itself).
func (s *Store) ContentRadioID(ctx context.Context, radioID int) (int, error) {
	var id int
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE((SELECT target_radio_id FROM radio_merges WHERE radio_id = ?), id) FROM radios WHERE id = ?`,
		radioID, radioID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// maxFinished is how many finished episodes a radio keeps. Above it, the ones finished first are removed, so they
// show as unread again. A variable, so tests can lower it.
var maxFinished = limit.User(10000)

// trimFinished removes the finished episodes of radioID above maxFinished, oldest first. The rowid grows with every
// insert, so it is their order.
func trimFinished(ctx context.Context, tx *sql.Tx, radioID int) error {
	_, err := tx.ExecContext(ctx,
		`DELETE FROM finished_episodes WHERE radio_id = ? AND rowid <= (
			SELECT rowid FROM finished_episodes WHERE radio_id = ? ORDER BY rowid DESC LIMIT 1 OFFSET ?)`,
		radioID, radioID, maxFinished)
	return err
}

// FinishedURLs returns the episode URLs that radioKey has finished.
func (s *Store) FinishedURLs(ctx context.Context, radioKey int) (map[string]bool, error) {
	urls, err := queryAll(ctx, s.db,
		`SELECT url FROM finished_episodes WHERE radio_id = ?`,
		func(r *sql.Rows) (string, error) {
			var u string
			err := r.Scan(&u)
			return u, err
		}, radioKey)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(urls))
	for _, u := range urls {
		set[u] = true
	}
	return set, nil
}

// IsFinished reports whether radioKey has finished the episode URL.
func (s *Store) IsFinished(ctx context.Context, radioKey int, episodeURL string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM finished_episodes WHERE radio_id = ? AND url = ?`, radioKey, episodeURL).Scan(&n)
	return n > 0, err
}

// SetFinished marks an episode URL as finished (true) or unread (false) for radioKey. A radio keeps the last
// maxFinished finished episodes.
func (s *Store) SetFinished(ctx context.Context, radioKey int, episodeURL string, finished bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := requireRadio(ctx, tx, radioKey); err != nil {
		return err
	}
	if err := checkURL("url", episodeURL, true); err != nil {
		return err
	}
	if finished {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO finished_episodes (radio_id, url) VALUES (?, ?)`, radioKey, episodeURL); err != nil {
			return err
		}
		if err := trimFinished(ctx, tx, radioKey); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx,
		`DELETE FROM finished_episodes WHERE radio_id = ? AND url = ?`, radioKey, episodeURL); err != nil {
		return err
	}
	return tx.Commit()
}
