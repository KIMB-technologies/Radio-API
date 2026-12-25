package api

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/images"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// logoSite serves a PNG logo at /logo.png, and 404 elsewhere.
func logoSite(t *testing.T) *httptest.Server {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/logo.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)
	return srv
}

func isPNG(b []byte) bool {
	return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
}

// TestImageRoute checks the logo route of a radio: no login, the default image for entries without a
// logo, the outside logo with the cache off, the cache with it on, and the minimal build's 501.
func TestImageRoute(t *testing.T) {
	site := logoSite(t)
	f := newFixture(t)
	var cache *images.Cache
	if images.Available {
		var err error
		cache, err = images.New(t.TempDir(), outbound.NewClient(true), time.Minute)
		if err != nil {
			t.Fatal(err)
		}
	}
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true,
		CacheExpire: time.Minute, ImageCache: cache}, func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	base := "/api/radios/" + itoa(radio.Id)

	noLogo := expectJSON[Item](f, f.do("POST", base+"/items", adminToken, ItemInput{
		Kind: "station", Name: "No Logo", Url: "https://example.com/a.mp3", Type: "radio"}), http.StatusCreated)
	logo := site.URL + "/logo.png"
	withLogo := expectJSON[Item](f, f.do("POST", base+"/items", adminToken, ItemInput{
		Kind: "station", Name: "Logo", Url: "https://example.com/b.mp3", Type: "radio", Logo: &logo}), http.StatusCreated)

	// the logo links of the Radio-API carry the radio_token; a logo is refused without it
	stored, err := f.st.GetRadio(context.Background(), radio.Id)
	if err != nil {
		t.Fatal(err)
	}
	tokenQuery := "?radio_token=" + stored.RadioToken
	imagePath := func(id string) string { return base + "/utils/image/" + id + tokenQuery }

	if !images.Available {
		// the minimal build has no image route
		f.expect(f.do("GET", imagePath(itoa(noLogo.Id)), "", nil), http.StatusNotImplemented)
		f.expect(f.do("GET", imagePath(itoa(withLogo.Id)), "", nil), http.StatusNotImplemented)
		return
	}

	// Without the radio_token or a login of the owner the route refuses, whatever the item. Another user's
	// login is refused as an unknown radio.
	bobToken := f.login(f.register("bob", "bob-secret").Username, "bob-secret")
	f.expect(f.do("GET", base+"/utils/image/"+itoa(noLogo.Id), "", nil), http.StatusUnauthorized)
	f.expect(f.do("GET", base+"/utils/image/"+itoa(noLogo.Id)+"?radio_token=short", "", nil), http.StatusUnauthorized)
	f.expect(f.do("GET", base+"/utils/image/"+itoa(noLogo.Id)+"?mac="+mac1, "", nil), http.StatusUnauthorized)
	f.expect(f.do("GET", base+"/utils/image/"+itoa(noLogo.Id), bobToken, nil), http.StatusNotFound)

	// The radio_token, or the owner's login, gets the image; the default image answers an entry without a logo,
	// and so does an unknown item.
	f.expect(f.do("GET", base+"/utils/image/"+itoa(noLogo.Id), adminToken, nil), http.StatusOK)
	rec := f.do("GET", imagePath(itoa(noLogo.Id)), "", nil)
	f.expect(rec, http.StatusOK)
	if rec.Header().Get("Content-Type") != "image/png" || !isPNG(rec.Body.Bytes()) {
		t.Errorf("default image: type %q, PNG %v", rec.Header().Get("Content-Type"), isPNG(rec.Body.Bytes()))
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("default image Cache-Control = %q, want no-cache", rec.Header().Get("Cache-Control"))
	}
	if got, want := rec.Header().Get("Content-Length"), itoa(rec.Body.Len()); got != want || got == "" {
		t.Errorf("default image Content-Length = %q, want %s", got, want)
	}
	f.expect(f.do("GET", imagePath("9999"), "", nil), http.StatusOK)

	// The cache is on: the logo is converted and served as PNG.
	rec = f.do("GET", imagePath(itoa(withLogo.Id)), "", nil)
	f.expect(rec, http.StatusOK)
	if !isPNG(rec.Body.Bytes()) || rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("cached logo: PNG %v, Cache-Control %q", isPNG(rec.Body.Bytes()), rec.Header().Get("Cache-Control"))
	}
	if got, want := rec.Header().Get("Content-Length"), itoa(rec.Body.Len()); got != want || got == "" {
		t.Errorf("cached logo Content-Length = %q, want %s", got, want)
	}

	// A Radio-Browser station the app has seen: its favicon is the logo. An unknown UUID is the default image.
	const uuid = "0123456789abcdef0123456789abcdef"
	if err := f.st.UpsertBrowserStations(context.Background(), []store.BrowserStation{
		{UUID: uuid, Name: "Browser FM", URL: "https://example.com/fm.mp3", Logo: site.URL + "/logo.png", FetchedAt: 1},
	}); err != nil {
		t.Fatal(err)
	}
	rec = f.do("GET", imagePath(uuid), "", nil)
	f.expect(rec, http.StatusOK)
	if !isPNG(rec.Body.Bytes()) || rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("Radio-Browser logo: PNG %v, Cache-Control %q", isPNG(rec.Body.Bytes()), rec.Header().Get("Cache-Control"))
	}
	rec = f.do("GET", imagePath("fedcba9876543210fedcba9876543210"), "", nil)
	f.expect(rec, http.StatusOK)
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("unknown Radio-Browser station: Cache-Control %q, want the default image", rec.Header().Get("Cache-Control"))
	}

	// Invalid IDs and unknown radios
	f.expect(f.do("GET", imagePath(itoa(withLogo.Id)+"X1"), "", nil), http.StatusBadRequest)
	f.expect(f.do("GET", imagePath("not-an-id"), "", nil), http.StatusBadRequest)
	f.expect(f.do("GET", "/api/radios/9999/utils/image/"+itoa(withLogo.Id)+tokenQuery, "", nil), http.StatusNotFound)

	// The JSON view of the station links to the image route, as the cache is on.
	station := expectJSON[RadioStation](f, f.do("GET", base+"/radio/station/"+itoa(withLogo.Id), adminToken, nil), http.StatusOK)
	if want := fmt.Sprintf("/api/radios/%d/utils/image/%d", radio.Id, withLogo.Id); station.Logo != want {
		t.Errorf("station logo = %q, want %q", station.Logo, want)
	}

	// Clearing the cache is for admins only, and removes the converted logos.
	f.expect(f.do("DELETE", "/api/admin/image-cache", "", nil), http.StatusUnauthorized)
	aliceToken := f.login(f.register("alice", "alice-secret").Username, "alice-secret")
	f.expect(f.do("DELETE", "/api/admin/image-cache", aliceToken, nil), http.StatusForbidden)
	cleared := expectJSON[ImageCacheCleared](f, f.do("DELETE", "/api/admin/image-cache", adminToken, nil), http.StatusOK)
	if cleared.Removed != 1 {
		t.Errorf("removed = %d, want 1 cached logo", cleared.Removed)
	}
}

// TestImageRouteWithCacheOff checks that with IMAGE_CACHE off a logo outside is redirected to, and that
// clearing the cache is not available.
func TestImageRouteWithCacheOff(t *testing.T) {
	if !images.Available {
		t.Skip("the minimal build has no image route")
	}
	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true,
		CacheExpire: time.Minute}, func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	base := "/api/radios/" + itoa(radio.Id)
	logo := "https://example.com/logo.png"
	item := expectJSON[Item](f, f.do("POST", base+"/items", adminToken, ItemInput{
		Kind: "station", Name: "Logo", Url: "https://example.com/b.mp3", Type: "radio", Logo: &logo}), http.StatusCreated)

	f.expect(f.do("GET", base+"/utils/image/"+itoa(item.Id), "", nil), http.StatusUnauthorized)
	stored, err := f.st.GetRadio(context.Background(), radio.Id)
	if err != nil {
		t.Fatal(err)
	}
	rec := f.do("GET", base+"/utils/image/"+itoa(item.Id)+"?radio_token="+stored.RadioToken, "", nil)
	f.expect(rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); got != logo {
		t.Errorf("Location = %q, want %q", got, logo)
	}

	station := expectJSON[RadioStation](f, f.do("GET", base+"/radio/station/"+itoa(item.Id), adminToken, nil), http.StatusOK)
	if station.Logo != logo {
		t.Errorf("station logo = %q, want the outside logo %q", station.Logo, logo)
	}
	f.expect(f.do("DELETE", "/api/admin/image-cache", adminToken, nil), http.StatusNotImplemented)
}
