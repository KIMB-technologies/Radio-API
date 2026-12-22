package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestLoginLifetime checks the expire parameter of the login: without it the token lives for TOKEN_EXPIRE, with
// it for the duration given, and a value that is not above zero or above a year is refused.
func TestLoginLifetime(t *testing.T) {
	f := newFixture(t)
	f.register("alice", "alice-secret")
	creds := Credentials{Username: "alice", Password: "alice-secret"}
	start := f.now.Truncate(time.Second)

	short := expectJSON[Session](f, f.do("POST", "/api/login", "", creds), http.StatusOK)
	if !short.ExpiresAt.Equal(start.Add(2 * time.Hour)) {
		t.Errorf("default expiry = %v, want TOKEN_EXPIRE (%v)", short.ExpiresAt, start.Add(2*time.Hour))
	}
	long := expectJSON[Session](f, f.do("POST", "/api/login?expire=720h", "", creds), http.StatusOK)
	if !long.ExpiresAt.Equal(start.Add(720 * time.Hour)) {
		t.Errorf("expire=720h: expiry = %v, want %v", long.ExpiresAt, start.Add(720*time.Hour))
	}

	// the long token outlives TOKEN_EXPIRE and ends at its own expiry
	f.now = f.now.Add(3 * time.Hour)
	f.expect(f.do("GET", "/api/me", long.Token, nil), http.StatusOK)
	f.expect(f.do("GET", "/api/me", short.Token, nil), http.StatusUnauthorized)
	f.now = f.now.Add(717 * time.Hour)
	f.expect(f.do("GET", "/api/me", long.Token, nil), http.StatusUnauthorized)

	// the year is the longest lifetime; above it, zero, negative, unitless or empty values are refused
	f.expect(f.do("POST", "/api/login?expire=8760h", "", creds), http.StatusOK)
	for _, bad := range []string{"", "soon", "0", "-1h", "8761h", "720"} {
		rec := f.do("POST", "/api/login?expire="+bad, "", creds)
		f.expect(rec, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "expire") {
			t.Errorf("expire=%q: error %q does not name the parameter", bad, rec.Body.String())
		}
	}
	// a refused expire creates no token
	rec := f.do("POST", "/api/login?expire=0", "", Credentials{Username: "alice", Password: "wrong-password"})
	f.expect(rec, http.StatusBadRequest)
}

// TestListUserTokens checks the listing of the tokens of a user: its own tokens for the user and for admins, 403
// for anyone else, 404 for an unknown user that an admin asks for, no expired tokens, and an empty list.
func TestListUserTokens(t *testing.T) {
	f := newFixture(t)
	alice := f.register("alice", "alice-secret")
	f.register("bob", "bob-secret")
	carol := f.register("carol", "carol-secret")
	bobToken := f.login("bob", "bob-secret")
	admin := f.login(adminUser, adminPW)
	aliceCreds := Credentials{Username: "alice", Password: "alice-secret"}
	start := f.now.Truncate(time.Second)

	short := expectJSON[Session](f, f.do("POST", "/api/login", "", aliceCreds), http.StatusOK)
	f.now = f.now.Add(10 * time.Minute)
	long := expectJSON[Session](f, f.do("POST", "/api/login?expire=720h", "", aliceCreds), http.StatusOK)
	path := fmt.Sprintf("/api/users/%d/tokens", alice.Id)

	// the user itself sees both tokens, oldest first, with their times and no token
	list := expectJSON[[]TokenInfo](f, f.do("GET", path, long.Token, nil), http.StatusOK)
	if len(list) != 2 {
		t.Fatalf("alice has %d tokens, want 2: %+v", len(list), list)
	}
	if !list[0].CreatedAt.Equal(start) || !list[0].ExpiresAt.Equal(start.Add(2*time.Hour)) {
		t.Errorf("first token = %+v, want made at %v, expiring after 2h", list[0], start)
	}
	if !list[1].CreatedAt.Equal(start.Add(10*time.Minute)) || !list[1].ExpiresAt.Equal(start.Add(10*time.Minute+720*time.Hour)) {
		t.Errorf("second token = %+v, want made after 10m, expiring after 720h", list[1])
	}
	if rec := f.do("GET", path, long.Token, nil); strings.Contains(rec.Body.String(), short.Token) {
		t.Errorf("the listing shows a token")
	}

	// an admin sees the same list
	if got := expectJSON[[]TokenInfo](f, f.do("GET", path, admin, nil), http.StatusOK); len(got) != 2 {
		t.Errorf("admin sees %d tokens of alice, want 2", len(got))
	}

	// another user is refused, whether or not the user it asks for exists
	f.expect(f.do("GET", path, bobToken, nil), http.StatusForbidden)
	f.expect(f.do("GET", "/api/users/9999/tokens", bobToken, nil), http.StatusForbidden)
	f.expect(f.do("GET", path, "", nil), http.StatusUnauthorized)
	f.expect(f.do("GET", "/api/users/9999/tokens", admin, nil), http.StatusNotFound)

	// an expired token is not listed: after 3h the short one is gone
	f.now = f.now.Add(3 * time.Hour)
	list = expectJSON[[]TokenInfo](f, f.do("GET", path, long.Token, nil), http.StatusOK)
	if len(list) != 1 || !list[0].ExpiresAt.Equal(start.Add(10*time.Minute+720*time.Hour)) {
		t.Errorf("after 3h: tokens = %+v, want only the long one", list)
	}

	// a user without tokens gets an empty list, not null (the admin token of the start has expired by now)
	admin = f.login(adminUser, adminPW)
	rec := f.do("GET", fmt.Sprintf("/api/users/%d/tokens", carol.Id), admin, nil)
	f.expect(rec, http.StatusOK)
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Errorf("tokens of carol = %q, want []", got)
	}
}

// TestChangeOwnPassword checks that a user changes its password with the current one, that the token of the
// request stays valid while its other tokens are revoked, and that the new password logs in.
func TestChangeOwnPassword(t *testing.T) {
	f := newFixture(t)
	f.register("alice", "alice-secret")
	token := f.login("alice", "alice-secret")
	other := f.login("alice", "alice-secret")
	bob := f.register("bob", "bob-secret-1")
	bobToken := f.login("bob", "bob-secret-1")
	path := "/api/me/password"

	f.expect(f.do("PUT", path, "", PasswordChange{CurrentPassword: "alice-secret", NewPassword: "new-secret"}), http.StatusUnauthorized)
	f.expect(f.do("PUT", path, token, PasswordChange{CurrentPassword: "wrong-secret", NewPassword: "new-secret"}), http.StatusForbidden)
	f.expect(f.do("PUT", path, token, PasswordChange{CurrentPassword: "alice-secret", NewPassword: "short"}), http.StatusBadRequest)
	f.expect(f.do("PUT", path, token, PasswordChange{CurrentPassword: "alice-secret", NewPassword: "new-secret"}), http.StatusNoContent)

	f.expect(f.do("GET", "/api/me", token, nil), http.StatusOK)
	f.expect(f.do("GET", "/api/me", other, nil), http.StatusUnauthorized)
	f.expect(f.do("POST", "/api/login", "", Credentials{Username: "alice", Password: "alice-secret"}), http.StatusUnauthorized)
	f.login("alice", "new-secret")
	// another user is not touched
	if me := f.me(bobToken); me.Id != bob.Id {
		t.Errorf("bob after alice's change = %+v", me)
	}
}
