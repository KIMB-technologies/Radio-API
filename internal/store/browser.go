package store

import (
	"context"
	"database/sql"
	"errors"
)

// browserLastMax is how many last streams a radio keeps in all: Radio-Browser stations and its own
// stations and podcasts share this one quota. Adding a last stream removes the least recently played ones above it.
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
// A station played again moves to the front. The last streams of the radio are trimmed to browserLastMax.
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
	if err := trimLastStreams(ctx, tx, radioID); err != nil {
		return err
	}
	return tx.Commit()
}

// trimLastStreams removes the last streams of radioID above browserLastMax, least recently played first.
// It runs on every add, so the quota covers Radio-Browser stations and own items together.
func trimLastStreams(ctx context.Context, tx *sql.Tx, radioID int) error {
	_, err := tx.ExecContext(ctx,
		`DELETE FROM last_streams WHERE radio_id = ? AND rowid NOT IN (
			SELECT rowid FROM last_streams WHERE radio_id = ? ORDER BY played_at DESC, rowid DESC LIMIT ?)`,
		radioID, radioID, browserLastMax)
	return err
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
	if err := trimLastStreams(ctx, tx, radioID); err != nil {
		return err
	}
	return tx.Commit()
}

// RecentStream is one of the last streams of a radio: a station or podcast of the radio (Item), or a
// Radio-Browser station (Browser). Exactly one of the two is set.
type RecentStream struct {
	PlayedAt int64
	Item     *Item
	Browser  *BrowserStation
}

// ListLastStreams returns the last streams of radioID, newest first: its stations and podcasts and the
// Radio-Browser stations it played.
func (s *Store) ListLastStreams(ctx context.Context, radioID int) ([]RecentStream, error) {
	if err := requireRadio(ctx, s.db, radioID); err != nil {
		return nil, err
	}
	return queryAll(ctx, s.db,
		`SELECT l.played_at,
			i.id, COALESCE(i.radio_id, 0), COALESCE(i.kind, ''), COALESCE(i.name, ''), COALESCE(i.description, ''),
			COALESCE(i.logo, ''), COALESCE(i.url, ''), COALESCE(i.type, ''), COALESCE(i.final_url, 0),
			COALESCE(i.proxy, 0), i.category_id,
			k.uuid, COALESCE(k.name, ''), COALESCE(k.url, ''), COALESCE(k.logo, ''), COALESCE(k.description, ''),
			COALESCE(k.fetched_at, 0)
		 FROM last_streams l
		 LEFT JOIN items i ON i.id = l.item_id
		 LEFT JOIN radio_browser_known k ON k.uuid = l.browser_uuid
		 WHERE l.radio_id = ? ORDER BY l.played_at DESC, l.rowid DESC`,
		func(r *sql.Rows) (RecentStream, error) {
			var (
				rs     RecentStream
				itemID sql.NullInt64
				catID  sql.NullInt64
				uuid   sql.NullString
				it     Item
				b      BrowserStation
			)
			err := r.Scan(&rs.PlayedAt,
				&itemID, &it.RadioID, &it.Kind, &it.Name, &it.Description, &it.Logo, &it.URL, &it.Type,
				&it.FinalURL, &it.Proxy, &catID,
				&uuid, &b.Name, &b.URL, &b.Logo, &b.Description, &b.FetchedAt)
			if err != nil {
				return RecentStream{}, err
			}
			if itemID.Valid {
				it.ID = int(itemID.Int64)
				if catID.Valid {
					c := int(catID.Int64)
					it.CategoryID = &c
				}
				rs.Item = &it
				return rs, nil
			}
			b.UUID = uuid.String
			rs.Browser = &b
			return rs, nil
		}, radioID)
}

// GetBrowserStation returns the cached Radio-Browser station with the UUID uuid, or ErrNotFound. Only
// stations the app has seen are cached, so this never asks Radio-Browser.
func (s *Store) GetBrowserStation(ctx context.Context, uuid string) (BrowserStation, error) {
	var b BrowserStation
	err := s.db.QueryRowContext(ctx,
		`SELECT uuid, COALESCE(name, ''), COALESCE(url, ''), COALESCE(logo, ''), COALESCE(description, ''), fetched_at
		 FROM radio_browser_known WHERE uuid = ?`, uuid).
		Scan(&b.UUID, &b.Name, &b.URL, &b.Logo, &b.Description, &b.FetchedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return BrowserStation{}, ErrNotFound
	}
	return b, err
}
