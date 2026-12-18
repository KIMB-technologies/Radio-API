package store

import (
	"context"
	"database/sql"
)

// browserLastMax is how many Radio-Browser stations a radio keeps in its last streams.
const browserLastMax = 40

// browserKnownMax is how many Radio-Browser stations are kept in radio_browser_known. Above it, the stations
// fetched longest ago are removed, those not in any last streams first. A last stream of a removed station goes with it.
// A variable, so tests can lower it.
var browserKnownMax = 10000

// UpsertBrowserStations caches Radio-Browser stations. The UUID of a station is its 32 digit hex ID
// without dashes. Known stations get their cached data replaced.
func (s *Store) UpsertBrowserStations(ctx context.Context, stations []BrowserStation) error {
	if len(stations) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, b := range stations {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO radio_browser_known (uuid, name, url, logo, description, fetched_at) VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT (uuid) DO UPDATE SET name = excluded.name, url = excluded.url, logo = excluded.logo,
			 description = excluded.description, fetched_at = excluded.fetched_at`,
			b.UUID, b.Name, b.URL, b.Logo, b.Description, b.FetchedAt); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM radio_browser_known WHERE uuid IN (
			SELECT k.uuid FROM radio_browser_known k
			ORDER BY EXISTS (SELECT 1 FROM last_streams l WHERE l.browser_uuid = k.uuid), k.fetched_at, k.uuid
			LIMIT max(0, (SELECT COUNT(*) FROM radio_browser_known) - ?))`,
		browserKnownMax); err != nil {
		return err
	}
	return tx.Commit()
}

// AddLastStream records that radioID played the cached Radio-Browser station uuid at playedAt.
// A station played again moves to the front. Only the newest browserLastMax Radio-Browser entries are kept.
func (s *Store) AddLastStream(ctx context.Context, radioID int, uuid string, playedAt int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := requireRadio(ctx, tx, radioID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO last_streams (radio_id, item_id, browser_uuid, played_at) VALUES (?, NULL, ?, ?)
		 ON CONFLICT (radio_id, browser_uuid) DO UPDATE SET played_at = excluded.played_at`,
		radioID, uuid, playedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM last_streams WHERE radio_id = ? AND browser_uuid IS NOT NULL AND browser_uuid NOT IN (
			SELECT browser_uuid FROM last_streams WHERE radio_id = ? AND browser_uuid IS NOT NULL
			ORDER BY played_at DESC, browser_uuid DESC LIMIT ?)`,
		radioID, radioID, browserLastMax); err != nil {
		return err
	}
	return tx.Commit()
}

// AddLastItemStream records that radioID played its own station or podcast item itemID at playedAt.
// The item must belong to radioID, else ErrNotFound. A played item again moves to the front.
func (s *Store) AddLastItemStream(ctx context.Context, radioID, itemID int, playedAt int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := requireRadio(ctx, tx, radioID); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM items WHERE id = ? AND radio_id = ?`, itemID, radioID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO last_streams (radio_id, item_id, browser_uuid, played_at) VALUES (?, ?, NULL, ?)
		 ON CONFLICT (radio_id, item_id) DO UPDATE SET played_at = excluded.played_at`,
		radioID, itemID, playedAt); err != nil {
		return err
	}
	return tx.Commit()
}

// ListLastStreams returns the Radio-Browser stations radioID played, newest first.
func (s *Store) ListLastStreams(ctx context.Context, radioID int) ([]BrowserStation, error) {
	if err := requireRadio(ctx, s.db, radioID); err != nil {
		return nil, err
	}
	return queryAll(ctx, s.db,
		`SELECT k.uuid, k.name, k.url, k.logo, k.description, k.fetched_at
		 FROM last_streams l JOIN radio_browser_known k ON k.uuid = l.browser_uuid
		 WHERE l.radio_id = ? ORDER BY l.played_at DESC, k.uuid DESC`,
		func(r *sql.Rows) (BrowserStation, error) {
			var b BrowserStation
			err := r.Scan(&b.UUID, &b.Name, &b.URL, &b.Logo, &b.Description, &b.FetchedAt)
			return b, err
		}, radioID)
}
