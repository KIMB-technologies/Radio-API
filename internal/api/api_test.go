package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	buildinfo "kimb-technologies.eu/radio-api"
	"kimb-technologies.eu/radio-api/internal/radioapi/jsonapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/xmlapi"
	"kimb-technologies.eu/radio-api/internal/store"
)

const (
	adminUser = "admin"
	adminPW   = "admin-password"
	mac1      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	mac2      = "bbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	mac3      = "cccccccccccccccccccccccccccc"
	rid1      = "NAJJG59PI2"
	rid2      = "ABCDEF1234"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// fixture is an API with an injectable clock and the initial admin already created.
type fixture struct {
	t   *testing.T
	st  *store.Store
	h   http.Handler
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, st: openStore(t), now: time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)}
	if err := EnsureInitialAdmin(context.Background(), f.st, adminUser, adminPW); err != nil {
		t.Fatal(err)
	}
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true}, func() time.Time { return f.now })
	return f
}

// do sends a request with an optional JSON body and bearer token.
func (f *fixture) do(method, path, token string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	if body == nil {
		return f.raw(method, path, token, nil)
	}
	b, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.raw(method, path, token, bytes.NewReader(b))
}

func (f *fixture) raw(method, path, token string, body io.Reader) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, body)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func (f *fixture) expect(rec *httptest.ResponseRecorder, want int) {
	f.t.Helper()
	if rec.Code != want {
		f.t.Fatalf("status = %d, want %d; body: %s", rec.Code, want, rec.Body.String())
	}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func (f *fixture) register(username, password string) User {
	f.t.Helper()
	rec := f.do("POST", "/api/register", "", Credentials{Username: username, Password: password})
	f.expect(rec, http.StatusCreated)
	return decode[User](f.t, rec)
}

func (f *fixture) login(username, password string) string {
	f.t.Helper()
	rec := f.do("POST", "/api/login", "", Credentials{Username: username, Password: password})
	f.expect(rec, http.StatusOK)
	return decode[Session](f.t, rec).Token
}

func (f *fixture) me(token string) User {
	f.t.Helper()
	rec := f.do("GET", "/api/me", token, nil)
	f.expect(rec, http.StatusOK)
	return decode[User](f.t, rec)
}

func (f *fixture) createRadio(adminToken, mac, rid string, userID *int) Radio {
	f.t.Helper()
	rec := f.do("POST", "/api/admin/radios", adminToken, RadioInput{Mac: &mac, RId: &rid, UserId: userID})
	f.expect(rec, http.StatusCreated)
	return decode[Radio](f.t, rec)
}

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }
func boolPtr(b bool) *bool    { return &b }

func TestEnsureInitialAdmin(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)

	if err := EnsureInitialAdmin(ctx, st, "", ""); err == nil {
		t.Error("empty database without ADMIN_USER/ADMIN_PW: expected error")
	}
	if err := EnsureInitialAdmin(ctx, st, adminUser, ""); err == nil {
		t.Error("only ADMIN_USER set: expected error")
	}
	if err := EnsureInitialAdmin(ctx, st, "", adminPW); err == nil {
		t.Error("only ADMIN_PW set: expected error")
	}
	if err := EnsureInitialAdmin(ctx, st, "bad name", adminPW); err == nil {
		t.Error("invalid ADMIN_USER: expected error")
	}
	if err := EnsureInitialAdmin(ctx, st, adminUser, "short"); err == nil {
		t.Error("too short ADMIN_PW: expected error")
	}
	if err := EnsureInitialAdmin(ctx, st, adminUser, adminPW); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	if err := EnsureInitialAdmin(ctx, st, "", ""); err != nil {
		t.Errorf("existing user without credentials: %v", err)
	}
}

func TestEnsureInitialAdminResetsPassword(t *testing.T) {
	f := newFixture(t)
	oldToken := f.login(adminUser, adminPW)

	if err := EnsureInitialAdmin(context.Background(), f.st, adminUser, "second-password"); err != nil {
		t.Fatal(err)
	}
	f.expect(f.do("GET", "/api/me", oldToken, nil), http.StatusUnauthorized)
	f.expect(f.do("POST", "/api/login", "", Credentials{Username: adminUser, Password: adminPW}), http.StatusUnauthorized)
	f.login(adminUser, "second-password")
}

func TestRegisterLoginAndMe(t *testing.T) {
	f := newFixture(t)

	u := f.register("alice", "alice-secret")
	if u.Username != "alice" || u.IsAdmin {
		t.Errorf("registered user = %+v", u)
	}
	f.expect(f.do("POST", "/api/register", "", Credentials{Username: "alice", Password: "other-secret"}), http.StatusConflict)
	f.expect(f.do("POST", "/api/register", "", Credentials{Username: "bad name", Password: "alice-secret"}), http.StatusBadRequest)
	f.expect(f.do("POST", "/api/register", "", Credentials{Username: "bob", Password: "short"}), http.StatusBadRequest)

	f.expect(f.do("POST", "/api/login", "", Credentials{Username: "alice", Password: "wrong-secret"}), http.StatusUnauthorized)
	f.expect(f.do("POST", "/api/login", "", Credentials{Username: "nobody", Password: "wrong-secret"}), http.StatusUnauthorized)

	rec := f.do("POST", "/api/login", "", Credentials{Username: "alice", Password: "alice-secret"})
	f.expect(rec, http.StatusOK)
	s := decode[Session](t, rec)
	if s.Token == "" || !s.ExpiresAt.Equal(f.now.Add(2*time.Hour)) {
		t.Errorf("session = %+v, want expiry in 2h", s)
	}

	if me := f.me(s.Token); me.Username != "alice" {
		t.Errorf("GET /api/me = %+v", me)
	}
	f.expect(f.do("GET", "/api/me", "", nil), http.StatusUnauthorized)
	f.expect(f.do("GET", "/api/me", "bogus", nil), http.StatusUnauthorized)
}

func TestRegisterDisabled(t *testing.T) {
	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour}, func() time.Time { return f.now })

	f.expect(f.do("POST", "/api/register", "", Credentials{Username: "alice", Password: "alice-secret"}), http.StatusForbidden)

	adminToken := f.login(adminUser, adminPW)
	f.expect(f.do("POST", "/api/admin/users", adminToken, NewUser{Username: "alice", Password: "alice-secret", IsAdmin: boolPtr(false)}), http.StatusCreated)
	f.login("alice", "alice-secret")
}

func TestLoginCookie(t *testing.T) {
	f := newFixture(t)
	f.register("alice", "alice-secret")

	rec := f.do("POST", "/api/login", "", Credentials{Username: "alice", Password: "alice-secret"})
	f.expect(rec, http.StatusOK)
	token := decode[Session](t, rec).Token
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != tokenCookie {
		t.Fatalf("cookies = %+v, want one %s cookie", cookies, tokenCookie)
	}
	c := cookies[0]
	// not Secure: the cookie must come back over plain HTTP too
	if c.Value != token || !c.HttpOnly || c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("login cookie = %+v", c)
	}

	withCookie := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		return rec
	}
	f.expect(withCookie("GET", "/api/me"), http.StatusOK)

	out := withCookie("POST", "/api/logout")
	f.expect(out, http.StatusNoContent)
	for _, cleared := range out.Result().Cookies() {
		if cleared.Name == tokenCookie && cleared.MaxAge >= 0 {
			t.Errorf("logout cookie = %+v, want it removed", cleared)
		}
	}
	f.expect(f.do("GET", "/api/me", token, nil), http.StatusUnauthorized)
}

func TestTokenExpiryAndLogout(t *testing.T) {
	f := newFixture(t)
	f.register("alice", "alice-secret")

	tok := f.login("alice", "alice-secret")
	f.now = f.now.Add(time.Hour + 59*time.Minute)
	f.expect(f.do("GET", "/api/me", tok, nil), http.StatusOK)
	f.now = f.now.Add(2 * time.Minute)
	f.expect(f.do("GET", "/api/me", tok, nil), http.StatusUnauthorized)

	tok1 := f.login("alice", "alice-secret")
	tok2 := f.login("alice", "alice-secret")
	f.expect(f.do("POST", "/api/logout", tok1, nil), http.StatusNoContent)
	f.expect(f.do("GET", "/api/me", tok1, nil), http.StatusUnauthorized)
	f.expect(f.do("GET", "/api/me", tok2, nil), http.StatusOK)
}

func TestPasswordChangeRevokesTokens(t *testing.T) {
	f := newFixture(t)
	alice := f.register("alice", "alice-secret")
	oldToken := f.login("alice", "alice-secret")
	adminToken := f.login(adminUser, adminPW)

	rec := f.do("PUT", "/api/admin/users/"+itoa(alice.Id), adminToken,
		UserUpdate{Username: "alice", IsAdmin: false, Password: strPtr("new-alice-secret")})
	f.expect(rec, http.StatusOK)

	f.expect(f.do("GET", "/api/me", oldToken, nil), http.StatusUnauthorized)
	f.expect(f.do("POST", "/api/login", "", Credentials{Username: "alice", Password: "alice-secret"}), http.StatusUnauthorized)
	f.login("alice", "new-alice-secret")
}

func TestClaimRadio(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	alice := f.register("alice", "alice-secret")
	f.register("bob", "bob-secret-1")
	aliceToken := f.login("alice", "alice-secret")
	bobToken := f.login("bob", "bob-secret-1")

	radio := f.createRadio(adminToken, mac1, rid1, nil)
	if radio.UserId != nil || radio.Code == "" {
		t.Fatalf("created radio = %+v", radio)
	}

	claim := func(token, code string) *httptest.ResponseRecorder {
		return f.do("POST", "/api/radios/claim", token, Claim{Code: code})
	}
	rec := claim(aliceToken, radio.Code)
	f.expect(rec, http.StatusOK)
	if got := decode[Radio](t, rec); got.UserId == nil || *got.UserId != alice.Id {
		t.Errorf("claimed radio owner = %v, want %d", got.UserId, alice.Id)
	}
	f.expect(claim(bobToken, radio.Code), http.StatusConflict)
	f.expect(claim(aliceToken, radio.Code), http.StatusConflict)
	f.expect(claim(aliceToken, "Zabcd"), http.StatusNotFound)
	f.expect(claim(aliceToken, "not-a-code"), http.StatusBadRequest)
	f.expect(claim("", radio.Code), http.StatusUnauthorized)

	list := decode[[]Radio](t, f.do("GET", "/api/radios", aliceToken, nil))
	if len(list) != 1 || list[0].Code != radio.Code {
		t.Errorf("alice radios = %+v", list)
	}
	stored, err := f.st.GetRadio(context.Background(), radio.Id)
	if err != nil {
		t.Fatal(err)
	}
	admins := decode[[]Radio](t, f.do("GET", "/api/admin/radios", adminToken, nil))
	if stored.LastSeen.Unix() == 0 || len(list) != 1 || !list[0].LastSeen.Equal(stored.LastSeen) ||
		len(admins) != 1 || !admins[0].LastSeen.Equal(stored.LastSeen) {
		t.Errorf("last seen: user list %+v, admin list %+v, want %v", list, admins, stored.LastSeen)
	}
	if list := decode[[]Radio](t, f.do("GET", "/api/radios", bobToken, nil)); len(list) != 0 {
		t.Errorf("bob radios = %+v, want none", list)
	}
}

func TestDeleteRadio(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	alice := f.register("alice", "alice-secret")
	bob := f.register("bob", "bob-secret-1")
	aliceToken := f.login("alice", "alice-secret")
	bobToken := f.login("bob", "bob-secret-1")

	aliceRadio := f.createRadio(adminToken, mac1, rid1, intPtr(alice.Id))
	bobRadio := f.createRadio(adminToken, mac2, rid2, intPtr(bob.Id))
	path := func(id int) string { return "/api/radios/" + itoa(id) }

	f.expect(f.do("DELETE", path(aliceRadio.Id), bobToken, nil), http.StatusNotFound)
	f.expect(f.do("DELETE", path(aliceRadio.Id), "", nil), http.StatusUnauthorized)
	f.expect(f.do("DELETE", path(aliceRadio.Id), aliceToken, nil), http.StatusNoContent)
	f.expect(f.do("DELETE", path(aliceRadio.Id), aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("DELETE", path(bobRadio.Id), adminToken, nil), http.StatusNoContent)
	f.expect(f.do("DELETE", "/api/radios/abc", adminToken, nil), http.StatusBadRequest)
}

func TestAdminOnly(t *testing.T) {
	f := newFixture(t)
	f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")

	for _, route := range []struct{ method, path string }{
		{"GET", "/api/admin/users"},
		{"POST", "/api/admin/users"},
		{"GET", "/api/admin/radios"},
		{"POST", "/api/admin/radios"},
		{"GET", "/api/admin/export"},
		{"POST", "/api/admin/import"},
		{"POST", "/api/admin/import-legacy"},
	} {
		f.expect(f.do(route.method, route.path, aliceToken, map[string]any{}), http.StatusForbidden)
		f.expect(f.do(route.method, route.path, "", map[string]any{}), http.StatusUnauthorized)
	}
}

func TestAdminUsers(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	admin := f.me(adminToken)

	rec := f.do("POST", "/api/admin/users", adminToken, NewUser{Username: "carol", Password: "carol-secret", IsAdmin: boolPtr(false)})
	f.expect(rec, http.StatusCreated)
	carol := decode[User](t, rec)
	if carol.IsAdmin {
		t.Errorf("carol = %+v, want no admin", carol)
	}
	f.expect(f.do("POST", "/api/admin/users", adminToken, NewUser{Username: "carol", Password: "carol-secret"}), http.StatusConflict)

	if list := decode[[]User](t, f.do("GET", "/api/admin/users", adminToken, nil)); len(list) != 2 {
		t.Errorf("users = %+v, want 2", list)
	}

	f.expect(f.do("PUT", "/api/admin/users/"+itoa(carol.Id), adminToken, UserUpdate{Username: "carol", IsAdmin: true}), http.StatusOK)
	f.expect(f.do("PUT", "/api/admin/users/"+itoa(admin.Id), adminToken, UserUpdate{Username: adminUser, IsAdmin: false}), http.StatusConflict)
	f.expect(f.do("PUT", "/api/admin/users/9999", adminToken, UserUpdate{Username: "ghost", IsAdmin: false}), http.StatusNotFound)
	f.expect(f.do("PUT", "/api/admin/users/"+itoa(carol.Id), adminToken, UserUpdate{Username: "bad name", IsAdmin: true}), http.StatusBadRequest)
	f.expect(f.do("PUT", "/api/admin/users/"+itoa(carol.Id), adminToken, UserUpdate{Username: "carol", IsAdmin: true, Password: strPtr("short")}), http.StatusBadRequest)

	f.expect(f.do("DELETE", "/api/admin/users/"+itoa(admin.Id), adminToken, nil), http.StatusConflict)
	f.expect(f.do("DELETE", "/api/admin/users/"+itoa(carol.Id), adminToken, nil), http.StatusNoContent)
	f.expect(f.do("DELETE", "/api/admin/users/"+itoa(carol.Id), adminToken, nil), http.StatusNotFound)
	f.expect(f.do("DELETE", "/api/admin/users/abc", adminToken, nil), http.StatusBadRequest)
	f.me(adminToken)
}

func TestAdminRadios(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)

	f.expect(f.do("POST", "/api/admin/radios", adminToken, RadioInput{Mac: strPtr(mac1), RId: strPtr(rid1), UserId: intPtr(9999)}), http.StatusBadRequest)
	f.expect(f.do("POST", "/api/admin/radios", adminToken, RadioInput{Mac: strPtr("xyz"), RId: strPtr(rid1)}), http.StatusBadRequest)

	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/admin/radios", adminToken, RadioInput{Mac: strPtr(mac1), RId: strPtr(rid2)}), http.StatusConflict)

	other := f.createRadio(adminToken, mac2, rid2, nil)
	rec := f.do("PUT", "/api/admin/radios/"+itoa(other.Id), adminToken, RadioInput{Mac: strPtr(mac2), RId: strPtr(rid1)})
	f.expect(rec, http.StatusConflict)
	f.expect(f.do("PUT", "/api/admin/radios/"+itoa(other.Id), adminToken, RadioInput{Mac: strPtr(mac2), RId: strPtr("bad")}), http.StatusBadRequest)
	f.expect(f.do("PUT", "/api/admin/radios/9999", adminToken, RadioInput{Mac: strPtr(mac2), RId: strPtr(rid2)}), http.StatusNotFound)

	rec = f.do("PUT", "/api/admin/radios/"+itoa(radio.Id), adminToken, RadioInput{Mac: strPtr(mac3), RId: strPtr(rid1)})
	f.expect(rec, http.StatusOK)
	if got := decode[Radio](t, rec); got.Code != radio.Code {
		t.Errorf("updated radio = %+v, want code %s", got, radio.Code)
	}
	if list := decode[[]Radio](t, f.do("GET", "/api/admin/radios", adminToken, nil)); len(list) != 2 {
		t.Errorf("admin radios = %+v, want 2", list)
	}
}

func TestExportImport(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	admin := f.me(adminToken)
	radio := f.createRadio(adminToken, mac1, rid1, intPtr(admin.Id))

	rec := f.do("GET", "/api/admin/export", adminToken, nil)
	f.expect(rec, http.StatusOK)
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="Radio-API_admin-export_2030-01-01_12-00-00.json"` {
		t.Errorf("Content-Disposition = %q", cd)
	}
	export := rec.Body.Bytes()

	// the export has the form of DatabaseExport in the spec
	dec := json.NewDecoder(bytes.NewReader(export))
	dec.DisallowUnknownFields()
	var doc DatabaseExport
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("export does not match DatabaseExport: %v\n%s", err, export)
	}
	if doc.AppVersion == nil || *doc.AppVersion != buildinfo.Current().Version {
		t.Errorf("app_version = %v, want %q", doc.AppVersion, buildinfo.Current().Version)
	}
	if !strings.Contains(string(export), mac1) {
		t.Fatalf("export does not contain the radio: %s", export)
	}

	f.expect(f.do("DELETE", "/api/radios/"+itoa(radio.Id), adminToken, nil), http.StatusNoContent)

	f.expect(f.raw("POST", "/api/admin/import", adminToken, strings.NewReader("{")), http.StatusBadRequest)
	f.me(adminToken)

	f.expect(f.raw("POST", "/api/admin/import", adminToken, bytes.NewReader(export)), http.StatusNoContent)
	f.expect(f.do("GET", "/api/me", adminToken, nil), http.StatusUnauthorized)
	newToken := f.login(adminUser, adminPW)
	list := decode[[]Radio](t, f.do("GET", "/api/admin/radios", newToken, nil))
	if len(list) != 1 || list[0].Mac == nil || *list[0].Mac != mac1 {
		t.Errorf("radios after import = %+v", list)
	}
}

func TestImportTooLarge(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)

	body := strings.NewReader(`{"x":"` + strings.Repeat("a", maxImportBody) + `"}`)
	f.expect(f.raw("POST", "/api/admin/import", adminToken, body), http.StatusRequestEntityTooLarge)
	f.me(adminToken)
}

func TestRadioSpecsServed(t *testing.T) {
	f := newFixture(t)
	h := newTestServer(f.st, testOptions{RadioSpecs: map[string][]byte{"radio-xml.yaml": []byte("openapi: 3.0.0\n")}}, func() time.Time { return f.now })

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/radio-xml.yaml", nil))
	f.expect(rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "openapi:") || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/yaml") {
		t.Error("radio XML spec is not served as YAML")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/", nil))
	for _, spec := range []string{"/api/radio-xml.yaml", "/api/radio-json.yaml"} { // Swagger UI and the plain page of the minimal build
		if !strings.Contains(rec.Body.String(), spec) {
			t.Errorf("docs page does not offer %s", spec)
		}
	}
}

// TestSpecVersion checks that the three specs are served with the version of the build, not with the placeholder.
func TestSpecVersion(t *testing.T) {
	f := newFixture(t)
	h := newTestServer(f.st, testOptions{RadioSpecs: map[string][]byte{
		"radio-xml.yaml":  xmlapi.Spec,
		"radio-json.yaml": jsonapi.Spec,
	}}, func() time.Time { return f.now })

	want := "\n  version: " + strconv.Quote(buildinfo.Current().Version) + "\n"
	for _, name := range []string{"openapi.yaml", "radio-xml.yaml", "radio-json.yaml"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/"+name, nil))
		f.expect(rec, http.StatusOK)
		info, _, _ := strings.Cut(rec.Body.String(), "\npaths:")
		if !strings.Contains(info, want) || strings.Contains(info, "0.0.0-dev") {
			t.Errorf("%s is not served with the version of the build", name)
		}
	}
}

func TestRequestBodyLimits(t *testing.T) {
	f := newFixture(t)
	f.expect(f.raw("POST", "/api/login", "", strings.NewReader(strings.Repeat(" ", maxJSONBody+1))), http.StatusRequestEntityTooLarge)
	f.expect(f.raw("POST", "/api/login", "", strings.NewReader(`{"username":"x"} {}`)), http.StatusBadRequest)
	f.expect(f.raw("POST", "/api/login", "", strings.NewReader(`{"username":"x","nope":1}`)), http.StatusBadRequest)
}

func TestRoutingAndSpec(t *testing.T) {
	f := newFixture(t)

	spec := f.do("GET", "/api/openapi.yaml", "", nil)
	f.expect(spec, http.StatusOK)
	if !strings.Contains(spec.Body.String(), "openapi:") {
		t.Error("spec is not served")
	}
	if ct := spec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/yaml") {
		t.Errorf("spec Content-Type = %q", ct)
	}

	rec := f.do("GET", "/api/nope", "", nil)
	f.expect(rec, http.StatusNotFound)
	if got := decode[Error](t, rec); got.Error == "" {
		t.Error("unknown route: expected JSON error document")
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

// A user can try 10 wrong codes in an hour; good codes and codes of the wrong form do not count.
func TestClaimLimit(t *testing.T) {
	f := newFixture(t)
	admin := f.login(adminUser, adminPW)
	f.register("guesser", "guesser-password")
	f.register("other", "other-password")
	guesser, other := f.login("guesser", "guesser-password"), f.login("other", "other-password")
	first, second := f.createRadio(admin, mac1, rid1, nil), f.createRadio(admin, mac2, rid2, nil)

	claim := func(token, code string, want int) {
		t.Helper()
		f.expect(f.do("POST", "/api/radios/claim", token, map[string]string{"code": code}), want)
	}
	claim(other, first.Code, http.StatusOK)
	claim(guesser, "not a code", http.StatusBadRequest)
	claim(guesser, first.Code, http.StatusConflict)
	for i := 1; i < maxWrongClaims; i++ {
		claim(guesser, "Z000"+itoa(i), http.StatusNotFound)
	}
	claim(guesser, "Zabcd", http.StatusTooManyRequests)
	claim(guesser, second.Code, http.StatusTooManyRequests)
	claim(other, second.Code, http.StatusOK)
}

// A page of another origin cannot act with the login cookie, also not from another port of the same host.
func TestOtherOriginIsRefused(t *testing.T) {
	f := newFixture(t)
	admin := f.login(adminUser, adminPW)
	send := func(method string, header map[string]string) int {
		body := `{"username":"new` + itoa(len(header)) + `","password":"new-password"}`
		req := httptest.NewRequest(method, "http://radio.test:8080/api/admin/users", strings.NewReader(body))
		req.Header.Set("Content-Type", "text/plain")
		for k, v := range header {
			req.Header.Set(k, v)
		}
		req.AddCookie(&http.Cookie{Name: tokenCookie, Value: admin})
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		return rec.Code
	}
	for name, header := range map[string]map[string]string{
		"same site":                 {"Sec-Fetch-Site": "same-site", "Origin": "http://radio.test:9999"},
		"cross site":                {"Sec-Fetch-Site": "cross-site", "Origin": "http://evil.test"},
		"other port, no fetch site": {"Origin": "http://radio.test:9999"},
	} {
		if code := send("POST", header); code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, code)
		}
		if code := send("GET", header); code != http.StatusOK {
			t.Errorf("%s, GET: %d, want 200", name, code)
		}
	}
	if code := send("POST", map[string]string{"Origin": "http://radio.test:8080"}); code != http.StatusCreated {
		t.Errorf("own page over plain HTTP: %d, want 201", code)
	}
	if code := send("POST", nil); code != http.StatusCreated {
		t.Errorf("client that is no browser: %d, want 201", code)
	}
}
