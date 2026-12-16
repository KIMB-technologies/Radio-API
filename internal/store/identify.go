package store

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
)

const (
	ridAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ" // legacy R-IDs: 20 characters, base36, upper case
	macAlphabet = "0123456789abcdef"                     // MAC: 40 hex digits, lower case
	ridLength   = 20
	macLength   = 40
	// registerAttempts bounds the retries when a generated identifier is already taken.
	registerAttempts = 5
)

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
// can be claimed later with its GUI code. Exactly one of mac and rid must be set.
//
// The missing identifier is generated, as the legacy app does: a radio created by MAC gets a random
// R-ID, a radio created by R-ID gets a random MAC. Known radios lacking one of them are completed.
func (s *Store) RegisterRadio(ctx context.Context, mac, rid *string) (Radio, error) {
	if (mac == nil) == (rid == nil) {
		return Radio{}, invalidf("exactly one of MAC and R-ID is required")
	}
	for attempt := 0; attempt < registerAttempts; attempt++ {
		rd, err := s.radioByIdentifier(ctx, mac, rid)
		if err == nil {
			return s.completeRadio(ctx, rd)
		}
		if !errors.Is(err, ErrNotFound) {
			return Radio{}, err
		}

		create := Radio{MAC: mac, RID: rid}
		if mac != nil {
			generated := randomString(ridLength, ridAlphabet)
			create.RID = &generated
		} else {
			generated := randomString(macLength, macAlphabet)
			create.MAC = &generated
		}
		rd, err = s.CreateRadio(ctx, create)
		if err == nil {
			return rd, nil
		}
		if !errors.Is(err, ErrConflict) {
			return Radio{}, err
		}
		// Another request registered the client, or the generated identifier is taken: look again.
	}
	return Radio{}, errors.New("register radio: no free identifier found")
}

// radioByIdentifier returns the radio of the given MAC or R-ID.
func (s *Store) radioByIdentifier(ctx context.Context, mac, rid *string) (Radio, error) {
	if mac != nil {
		return s.RadioByMAC(ctx, *mac)
	}
	return s.RadioByRID(ctx, *rid)
}

// completeRadio stores a generated identifier for a radio that lacks one.
func (s *Store) completeRadio(ctx context.Context, rd Radio) (Radio, error) {
	if rd.RID == nil {
		generated := randomString(ridLength, ridAlphabet)
		if _, err := s.db.ExecContext(ctx, `UPDATE radios SET r_id = ? WHERE id = ? AND r_id IS NULL`, generated, rd.ID); err != nil {
			return Radio{}, radioError(err)
		}
		rd.RID = &generated
	}
	if rd.MAC == nil {
		generated := randomString(macLength, macAlphabet)
		if _, err := s.db.ExecContext(ctx, `UPDATE radios SET mac = ? WHERE id = ? AND mac IS NULL`, generated, rd.ID); err != nil {
			return Radio{}, radioError(err)
		}
		rd.MAC = &generated
	}
	return rd, nil
}

// randomString returns n characters drawn uniformly from alphabet using crypto/rand.
func randomString(n int, alphabet string) string {
	var b strings.Builder
	max := big.NewInt(int64(len(alphabet)))
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic("crypto/rand failed: " + err.Error())
		}
		b.WriteByte(alphabet[idx.Int64()])
	}
	return b.String()
}
