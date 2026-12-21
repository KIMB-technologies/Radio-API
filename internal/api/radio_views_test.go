package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/service"
)

// getWithLanguage sends a GET with the Accept-Language header lang and the bearer token.
func getWithLanguage(f *fixture, path, token, lang string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept-Language", lang)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// TestRadioViews checks the views of a radio: the listings, the translated directory names, the type filter,
// the offset, and who may read them.
func TestRadioViews(t *testing.T) {
	clicks := make(chan string, 10)
	rb := radioBrowserServer(t, clicks)
	saved := browser.DefaultURL
	browser.DefaultURL = rb.URL
	t.Cleanup(func() { browser.DefaultURL = saved })

	texts, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true,
		CacheExpire: time.Minute, Texts: texts}, func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	f.register("bob", "bob-secret-1")
	aliceToken := f.login("alice", "alice-secret")
	bobToken := f.login("bob", "bob-secret-1")
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: radio.Code}), http.StatusOK)
	base := "/api/radios/" + itoa(radio.Id)
	view := base + "/radio"

	// Who may read the views: the owner and admins; anonymous callers are refused, others find nothing.
	f.expect(f.do("GET", view, "", nil), http.StatusUnauthorized)
	f.expect(f.do("GET", view, bobToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", view, adminToken, nil), http.StatusOK)

	// The start page: the directories in legacy order, each with the path of its page.
	cat := expectJSON[Category](f, f.do("POST", base+"/categories", aliceToken, CategoryInput{Name: "News"}), http.StatusCreated)
	station := expectJSON[Item](f, f.do("POST", base+"/items", aliceToken, ItemInput{
		Kind: "station", Name: "Radio One", Url: "https://example.com/one", Type: "radio", CategoryId: intPtr(cat.Id),
	}), http.StatusCreated)

	root := expectJSON[RadioList](f, f.do("GET", view, aliceToken, nil), http.StatusOK)
	if root.Previous != "" {
		t.Errorf("start page previous = %q, want none", root.Previous)
	}
	wantDirs := map[string]string{
		"Podcast":        base + "/radio/podcasts",
		"Radio stations": base + "/radio/stations",
		"Radio-Browser":  base + "/radio/radio-browser",
		"Recent":         base + "/radio/recent",
	}
	dirs := map[string]string{}
	for _, e := range root.Items {
		if e.Type == RadioEntryTypeDir {
			dirs[e.Name] = e.Url
		}
	}
	for name, u := range wantDirs {
		if dirs[name] != u {
			t.Errorf("directory %q = %q, want %q (all: %+v)", name, dirs[name], u, root.Items)
		}
	}

	// The directory names follow the language of the request.
	de := expectJSON[RadioList](f, getWithLanguage(f, view, aliceToken, "de-DE,de;q=0.9"), http.StatusOK)
	foundDE := false
	for _, e := range de.Items {
		if e.Type == RadioEntryTypeDir && e.Name == "Radiosender" && e.Url == base+"/radio/stations" {
			foundDE = true
		}
	}
	if !foundDE {
		t.Errorf("german start page = %+v, want the directory Radiosender", de.Items)
	}

	// A station shown is recorded in Recent, and its page is its category of stations.
	st := expectJSON[RadioStation](f, f.do("GET", base+"/radio/station/"+itoa(station.Id), aliceToken, nil), http.StatusOK)
	if want := fmt.Sprintf("%s/radio/category/%d?type=station", base, cat.Id); st.Previous != want {
		t.Errorf("station previous = %q, want %q", st.Previous, want)
	}
	recent := expectJSON[RadioList](f, f.do("GET", base+"/radio/recent", aliceToken, nil), http.StatusOK)
	if len(recent.Items) != 1 || recent.Items[0].Name != "Radio One" || recent.Items[0].Type != RadioEntryTypeStation {
		t.Errorf("recent = %+v, want the station", recent.Items)
	}

	// The category lists its stations; the type filter is station or podcast only.
	categoryPath := fmt.Sprintf("%s/radio/category/%d", base, cat.Id)
	cl := expectJSON[RadioList](f, f.do("GET", categoryPath+"?type=station", aliceToken, nil), http.StatusOK)
	if len(cl.Items) != 1 || cl.Items[0].Name != "Radio One" || cl.Items[0].Id == nil || *cl.Items[0].Id != itoa(station.Id) {
		t.Errorf("category = %+v, want the station", cl.Items)
	}
	f.expect(f.do("GET", categoryPath+"?type=album", aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("GET", base+"/radio/category/999", aliceToken, nil), http.StatusNotFound)

	// Radio-Browser: the overview is a page of its own; the offset of a list is not negative.
	f.expect(f.do("GET", base+"/radio/radio-browser", aliceToken, nil), http.StatusOK)
	f.expect(f.do("GET", base+"/radio/radio-browser/tags?offset=-1", aliceToken, nil), http.StatusBadRequest)

	// Malformed station and episode IDs are bad requests, unknown ones are not found.
	f.expect(f.do("GET", base+"/radio/station/not-a-station", aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("GET", base+"/radio/episodes/1X", aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("GET", base+"/radio/station/999", aliceToken, nil), http.StatusNotFound)
}

// TestRadioBrowserPathEscapesTheTerm checks that a Radio-Browser term with a percent sign, a slash, a space
// and an umlaut reaches Radio-Browser unchanged: the view path escapes it once, the term is decoded once by
// the router, and the Radio-Browser request escapes it once more.
func TestRadioBrowserPathEscapesTheTerm(t *testing.T) {
	const term = "a%b/ü x"
	got := viewPath(7, service.Place{Kind: service.PlaceBrowse, By: "tags", Term: term})
	if want := "/api/radios/7/radio/radio-browser/tags/a%25b%2F%C3%BC%20x"; got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}

	// A fake Radio-Browser that records the path it receives, decoded once.
	seen := make(chan string, 10)
	rb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.URL.Path
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(rb.Close)
	saved := browser.DefaultURL
	browser.DefaultURL = rb.URL
	t.Cleanup(func() { browser.DefaultURL = saved })

	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true}, func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("GET", "/api/radios/"+itoa(radio.Id)+"/radio/radio-browser/tags/"+url.PathEscape(term), adminToken, nil), http.StatusOK)

	select {
	case path := <-seen:
		if got := strings.TrimPrefix(path, "/json/stations/bytagexact/"); got != term {
			t.Errorf("radio-browser received term %q, want %q (path %q)", got, term, path)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("radio-browser was not asked")
	}
}

// TestAdminReadsEveryRadio checks the admin flow of the web UI: an admin reads the views of a radio of another
// user and of an unclaimed radio, as the admin radio list links to them; other users do not.
func TestAdminReadsEveryRadio(t *testing.T) {
	texts, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true,
		CacheExpire: time.Minute, Texts: texts}, func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	f.register("bob", "bob-secret-1")
	aliceToken := f.login("alice", "alice-secret")
	bobToken := f.login("bob", "bob-secret-1")

	owned := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: owned.Code}), http.StatusOK)
	unclaimed := f.createRadio(adminToken, mac2, rid2, nil)

	for _, id := range []int{owned.Id, unclaimed.Id} {
		view := "/api/radios/" + itoa(id) + "/radio"
		f.expect(f.do("GET", view, adminToken, nil), http.StatusOK)
		f.expect(f.do("GET", view, bobToken, nil), http.StatusNotFound)
	}
	root := expectJSON[RadioList](f, f.do("GET", "/api/radios/"+itoa(unclaimed.Id)+"/radio", adminToken, nil), http.StatusOK)
	var gui bool
	for _, e := range root.Items {
		gui = gui || e.Url == "/api/radios/"+itoa(unclaimed.Id)+"/radio" && strings.HasPrefix(e.Name, "GUI-Code")
	}
	if !gui {
		t.Error("the root of an unclaimed radio shows no GUI-Code entry")
	}
}
