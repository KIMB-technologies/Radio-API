package store

import (
	"context"
	"testing"
	"time"
)

// mergedRadios makes two users: a with the radios one and two (two merged into one), and b. It returns
// the users, the radios and the store.
func mergedRadios(t *testing.T) (s *Store, a, b User, one, two Radio) {
	t.Helper()
	s, _ = openTemp(t)
	ctx := context.Background()
	var err error
	if a, err = s.CreateUser(ctx, "a", "hash", false); err != nil {
		t.Fatal(err)
	}
	if b, err = s.CreateUser(ctx, "b", "hash", false); err != nil {
		t.Fatal(err)
	}
	if one, err = s.CreateRadio(ctx, Radio{UserID: &a.ID, MAC: ptr("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")}); err != nil {
		t.Fatal(err)
	}
	if two, err = s.CreateRadio(ctx, Radio{UserID: &a.ID, MAC: ptr("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMergeTarget(ctx, two.ID, one.Code, &a.ID); err != nil {
		t.Fatal(err)
	}
	return s, a, b, one, two
}

// contentOf returns the radio whose content id shows.
func contentOf(t *testing.T, s *Store, id int) int {
	t.Helper()
	key, err := s.ContentRadioID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// TestOwnerChangeReleasesRadio checks that an admin who gives a radio to another user does what an unclaim and
// a claim do: the radios of the old user no longer show its content, and its utility token is new.
func TestOwnerChangeReleasesRadio(t *testing.T) {
	s, _, b, one, two := mergedRadios(t)
	ctx := context.Background()

	got, err := s.UpdateRadio(ctx, one.ID, Radio{UserID: &b.ID, MAC: one.MAC})
	if err != nil {
		t.Fatalf("UpdateRadio: %v", err)
	}
	if *got.UserID != b.ID {
		t.Fatalf("user = %d, want %d", *got.UserID, b.ID)
	}
	if got.RadioToken == one.RadioToken {
		t.Fatal("radio_token not renewed on owner change")
	}
	if key := contentOf(t, s, two.ID); key != two.ID {
		t.Fatalf("radio of the old user still shows radio %d", key)
	}
}

// TestOwnerChangeOfMergedRadio checks that a merged radio given to another user uses its own content again.
func TestOwnerChangeOfMergedRadio(t *testing.T) {
	s, _, b, _, two := mergedRadios(t)
	if _, err := s.UpdateRadio(context.Background(), two.ID, Radio{UserID: &b.ID, MAC: two.MAC}); err != nil {
		t.Fatalf("UpdateRadio: %v", err)
	}
	if key := contentOf(t, s, two.ID); key != two.ID {
		t.Fatalf("radio of the new user shows radio %d of the old user", key)
	}
}

// TestSameOwnerKeepsMerges checks that an update with the same user (a new MAC, say) keeps the merges and the token.
func TestSameOwnerKeepsMerges(t *testing.T) {
	s, a, _, one, two := mergedRadios(t)
	got, err := s.UpdateRadio(context.Background(), one.ID, Radio{UserID: &a.ID, MAC: ptr("cccccccccccccccccccccccccccccccc")})
	if err != nil {
		t.Fatalf("UpdateRadio: %v", err)
	}
	if got.RadioToken != one.RadioToken {
		t.Fatal("radio_token renewed without an owner change")
	}
	if key := contentOf(t, s, two.ID); key != one.ID {
		t.Fatalf("merge lost: radio two shows %d, want %d", key, one.ID)
	}
}

// TestUnclaimRemovesMergesIntoRadio checks that the other radios of the user stop showing an unclaimed radio,
// which someone else may claim next.
func TestUnclaimRemovesMergesIntoRadio(t *testing.T) {
	s, _, _, one, two := mergedRadios(t)
	if err := s.UnclaimRadio(context.Background(), one.ID); err != nil {
		t.Fatalf("UnclaimRadio: %v", err)
	}
	if key := contentOf(t, s, two.ID); key != two.ID {
		t.Fatalf("radio two still shows the unclaimed radio %d", key)
	}
}

// TestDeleteUnusedRadios checks that only unclaimed radios without content that were not seen are removed.
func TestDeleteUnusedRadios(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "u", "hash", false)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(mac string, user *int) Radio {
		rd, err := s.CreateRadio(ctx, Radio{UserID: user, MAC: ptr(mac)})
		if err != nil {
			t.Fatal(err)
		}
		return rd
	}
	empty := mk("a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1", nil)
	claimed := mk("a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2", &u.ID)
	withItem := mk("a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3", nil)
	withCategory := mk("a4a4a4a4a4a4a4a4a4a4a4a4a4a4a4a4", nil)
	if _, err := s.CreateItem(ctx, withItem.ID, ItemInput{Kind: "station", Name: "S", URL: "http://example.com/s", Type: "radio"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCategory(ctx, withCategory.ID, "C", false); err != nil {
		t.Fatal(err)
	}

	// all were seen just now: nothing is old enough
	if n, err := s.DeleteUnusedRadios(ctx, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("DeleteUnusedRadios (recent) = %d, %v; want 0", n, err)
	}
	n, err := s.DeleteUnusedRadios(ctx, time.Now().Add(time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("DeleteUnusedRadios = %d, %v; want 1", n, err)
	}
	if _, err := s.GetRadio(ctx, empty.ID); err != ErrNotFound {
		t.Fatalf("empty unclaimed radio: err = %v, want ErrNotFound", err)
	}
	for _, rd := range []Radio{claimed, withItem, withCategory} {
		if _, err := s.GetRadio(ctx, rd.ID); err != nil {
			t.Fatalf("radio %d removed: %v", rd.ID, err)
		}
	}
}

// TestRegisterRadioRenewsLastSeen checks that a call of a known radio renews an old last-seen time.
func TestRegisterRadioRenewsLastSeen(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	mac := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rd, err := s.RegisterRadio(ctx, &mac, nil)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(rd.LastSeen) > time.Minute {
		t.Fatalf("new radio last seen %v", rd.LastSeen)
	}
	old := time.Now().Add(-48 * time.Hour).Unix()
	if _, err := s.db.ExecContext(ctx, `UPDATE radios SET last_seen = ? WHERE id = ?`, old, rd.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterRadio(ctx, &mac, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRadio(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(got.LastSeen) > time.Minute {
		t.Fatalf("last seen not renewed: %v", got.LastSeen)
	}
}

// A known radio works when its last-seen time cannot be saved, as on a full disk.
func TestRegisterRadioWithoutWrites(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	mac := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rd, err := s.RegisterRadio(ctx, &mac, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"UPDATE radios SET last_seen = 0", "PRAGMA query_only = ON"} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.RegisterRadio(ctx, &mac, nil); err != nil || got.ID != rd.ID {
		t.Errorf("known radio = %d, %v, want %d", got.ID, err, rd.ID)
	}
}
