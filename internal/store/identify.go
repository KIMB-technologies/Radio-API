package store

import (
	"context"
	"errors"
	"log"
)

// registerAttempts bounds the retries when a concurrent registration of the same client wins the race.
const registerAttempts = 5

// RadioByMAC returns the radio with the MAC address mac, or ErrNotFound.
func (s *Store) RadioByMAC(ctx context.Context, mac string) (Radio, error) {
	return radioOne(s.db.QueryRowContext(ctx, `SELECT `+radioColumns+` FROM radios WHERE mac = ?`, mac))
}

// RadioByRID returns the radio with the R-ID rid, or ErrNotFound.
func (s *Store) RadioByRID(ctx context.Context, rid string) (Radio, error) {
	return radioOne(s.db.QueryRowContext(ctx, `SELECT `+radioColumns+` FROM radios WHERE r_id = ?`, rid))
}

// RegisterRadio returns the radio of a client that identifies itself by its MAC (old radios, XML)
// or its R-ID (new radios, JSON). A client that is not known yet is created without user, so that it
// can be claimed later with its GUI code. A known radio gets its last-seen time renewed (see touchRadio).
// Exactly one of mac and rid must be set.
//
// The identifier the client did not send stays NULL. Nothing can send NULL, so the other identifier
// cannot collide with a real radio; SQLite's UNIQUE constraints allow any number of NULLs.
func (s *Store) RegisterRadio(ctx context.Context, mac, rid *string) (Radio, error) {
	if (mac == nil) == (rid == nil) {
		return Radio{}, invalidf("exactly one of MAC and R-ID is required")
	}
	for attempt := 0; attempt < registerAttempts; attempt++ {
		rd, err := s.radioByIdentifier(ctx, mac, rid)
		if err == nil {
			// the radio is known, so it works even if this cannot be saved, for example because the disk is full
			if err := s.touchRadio(ctx, &rd); err != nil {
				log.Printf("store: last-seen time of radio %d: %v", rd.ID, err)
			}
			return rd, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Radio{}, err
		}

		rd, err = s.CreateRadio(ctx, Radio{MAC: mac, RID: rid})
		if err == nil {
			return rd, nil
		}
		if !errors.Is(err, ErrConflict) {
			return Radio{}, err
		}
		// Another request registered the client meanwhile: look it up again.
	}
	return Radio{}, errors.New("register radio: client registered concurrently, too often")
}

// radioByIdentifier returns the radio of the given MAC or R-ID.
func (s *Store) radioByIdentifier(ctx context.Context, mac, rid *string) (Radio, error) {
	if mac != nil {
		return s.RadioByMAC(ctx, *mac)
	}
	return s.RadioByRID(ctx, *rid)
}
