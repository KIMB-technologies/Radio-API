package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/store"
)

const (
	jazzStationID  = "0123456789abcdef0123456789abcdef"
	jazzUUID       = "01234567-89ab-cdef-0123-456789abcdef"
	newsStationID  = "fedcba9876543210fedcba9876543210"
	newsUUID       = "fedcba98-7654-3210-fedc-ba9876543210"
	ftpUUID        = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	missingStation = "ffffffffffffffffffffffffffffffff"
)

func TestBrowserStationID(t *testing.T) {
	uuid, ok := browser.UUID("0123456789ABCDEF0123456789abcdef")
	if !ok || uuid != jazzUUID {
		t.Errorf("browser.UUID = %q, %v; want %q", uuid, ok, jazzUUID)
	}
	for _, bad := range []string{"", "0123", "0123456789abcdef0123456789abcdeg", "01234567-89ab-cdef-0123-456789abcdef"} {
		if _, ok := browser.UUID(bad); ok {
			t.Errorf("browser.UUID(%q) accepted an invalid ID", bad)
		}
	}
	if got := browser.StationID("01234567-89AB-CDEF-0123-456789ABCDEF"); got != jazzStationID {
		t.Errorf("browser.StationID = %q, want %q", got, jazzStationID)
	}
	if got := browser.StationID(jazzUUID); got != jazzStationID {
		t.Errorf("browser.StationID of dashed lowercase = %q", got)
	}
}

func TestCacheStation(t *testing.T) {
	now := int64(42)
	got, accepted := browser.CacheStation(browser.Station{
		StationUUID: "01234567-89AB-CDEF-0123-456789ABCDEF", Name: "  Jazz FM ", URL: "https://example.com/jazz.mp3",
		Language: "jazz", Country: "", State: "Hesse", Tags: "swing,jazz",
	}, now)
	if !accepted || got.UUID != jazzStationID || got.Name != "Jazz FM" || got.Description != "jazz, Hesse, swing,jazz" || got.FetchedAt != now {
		t.Errorf("browser.CacheStation = %+v, %v", got, accepted)
	}

	for name, u := range map[string]browser.Station{
		"no name":      {StationUUID: jazzUUID, Name: " ", URL: "https://example.com/x"},
		"ftp url":      {StationUUID: jazzUUID, Name: "Old", URL: "ftp://example.com/x"},
		"no host":      {StationUUID: jazzUUID, Name: "Old", URL: "https:///x"},
		"bad id":       {StationUUID: "xyz", Name: "Old", URL: "https://example.com/x"},
		"relative url": {StationUUID: jazzUUID, Name: "Old", URL: "/x.mp3"},
	} {
		if _, accepted := browser.CacheStation(u, now); accepted {
			t.Errorf("%s: station was accepted", name)
		}
	}
}

// TestCacheStationLimits checks that a cached station fits the item limits, so that it can be added as a station.
func TestCacheStationLimits(t *testing.T) {
	long := strings.Repeat("ä", 300)
	got, accepted := browser.CacheStation(browser.Station{
		StationUUID: jazzUUID, Name: long, URL: "https://example.com/x", Favicon: "ftp://example.com/logo.png", Tags: strings.Repeat("ä", 1100),
	}, 1)
	if !accepted {
		t.Fatal("station was not accepted")
	}
	if n := len([]rune(got.Name)); n != store.MaxNameLength {
		t.Errorf("name has %d runes, want %d", n, store.MaxNameLength)
	}
	if n := len([]rune(got.Description)); n != store.MaxDescLength {
		t.Errorf("description has %d runes, want %d", n, store.MaxDescLength)
	}
	if got.Logo != "" {
		t.Errorf("logo = %q, want none for a non-http address", got.Logo)
	}
}

// radioBrowserServer answers the Radio-Browser paths used by the app. Clicks are sent to clicks.
func radioBrowserServer(t *testing.T, clicks chan<- string) *httptest.Server {
	t.Helper()
	station := func(uuid, name, url string) map[string]any {
		return map[string]any{
			"stationuuid": uuid, "name": name, "url": url, "favicon": "",
			"language": "jazz", "country": "Germany", "state": "", "tags": "jazz,swing",
		}
	}
	jazz := station(jazzUUID, "Jazz FM", "https://example.com/jazz.mp3")
	news := station(newsUUID, "News 24", "https://example.com/news.mp3")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var list []map[string]any
		switch {
		case r.URL.Path == "/json/stations/search" && r.URL.Query().Get("hidebroken") == "true":
			// The unnamed and the ftp station are skipped.
			list = []map[string]any{
				jazz,
				station(jazzUUID, "", "https://example.com/x"),
				station(ftpUUID, "Old FTP", "ftp://example.com/x"),
			}
		case r.URL.Path == "/json/stations/byuuid":
			for _, s := range []map[string]any{jazz, news} {
				if strings.EqualFold(s["stationuuid"].(string), r.URL.Query().Get("uuids")) {
					list = append(list, s)
				}
			}
		case strings.HasPrefix(r.URL.Path, "/json/url/"):
			clicks <- strings.TrimPrefix(r.URL.Path, "/json/url/")
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(list)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRadioBrowserAPI(t *testing.T) {
	clicks := make(chan string, 10)
	rb := radioBrowserServer(t, clicks)
	saved := browser.DefaultURL
	browser.DefaultURL = rb.URL
	t.Cleanup(func() { browser.DefaultURL = saved })

	f := newFixture(t)
	// Local addresses are reachable here, as the fake Radio-Browser runs on 127.0.0.1.
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true},
		func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	f.register("bob", "bob-secret-1")
	aliceToken := f.login("alice", "alice-secret")
	bobToken := f.login("bob", "bob-secret-1")
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: radio.Code}), http.StatusOK)
	base := "/api/radios/" + itoa(radio.Id)

	// Search needs a login and a name.
	f.expect(f.do("GET", "/api/radio-browser/search?name=jazz", "", nil), http.StatusUnauthorized)
	f.expect(f.do("GET", "/api/radio-browser/search", aliceToken, nil), http.StatusBadRequest)
	found := expectJSON[[]BrowserStation](f, f.do("GET", "/api/radio-browser/search?name=jazz", aliceToken, nil), http.StatusOK)
	if len(found) != 1 || found[0].Id != jazzStationID || found[0].Name != "Jazz FM" ||
		found[0].Url != "https://example.com/jazz.mp3" || found[0].Description != "jazz, Germany, jazz,swing" {
		t.Fatalf("search = %+v", found)
	}

	// Nothing played yet.
	if list := expectJSON[[]BrowserStation](f, f.do("GET", base+"/radio-browser-recent", aliceToken, nil), http.StatusOK); len(list) != 0 {
		t.Errorf("last streams = %+v, want none", list)
	}

	// Showing a station gives its stream, counts the click and remembers the station.
	streams := map[string]struct{ uuid, url string }{
		jazzStationID: {jazzUUID, "https://example.com/jazz.mp3"},
		newsStationID: {newsUUID, "https://example.com/news.mp3"},
	}
	stationPath := func(id string) string { return base + "/radio/station/" + id }
	play := func(id string) {
		t.Helper()
		f.now = f.now.Add(time.Minute)
		st := expectJSON[RadioStation](f, f.do("GET", stationPath(id), aliceToken, nil), http.StatusOK)
		if st.Stream != streams[id].url {
			t.Errorf("station %s stream = %q, want %q", id, st.Stream, streams[id].url)
		}
		select {
		case uuid := <-clicks:
			if uuid != streams[id].uuid {
				t.Errorf("click for %q, want %q", uuid, streams[id].uuid)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("click was not counted at Radio-Browser")
		}
	}
	lastIDs := func() []string {
		t.Helper()
		var ids []string
		for _, s := range expectJSON[[]BrowserStation](f, f.do("GET", base+"/radio-browser-recent", aliceToken, nil), http.StatusOK) {
			ids = append(ids, s.Id)
		}
		return ids
	}
	play(jazzStationID)
	play(newsStationID)
	if got := lastIDs(); len(got) != 2 || got[0] != newsStationID || got[1] != jazzStationID {
		t.Fatalf("last streams = %v, want news then jazz", got)
	}
	play(jazzStationID)
	if got := lastIDs(); len(got) != 2 || got[0] != jazzStationID || got[1] != newsStationID {
		t.Errorf("replayed last streams = %v, want jazz then news", got)
	}

	// Invalid, unknown and foreign requests.
	f.expect(f.do("GET", stationPath("not-a-station"), aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("GET", stationPath(missingStation), aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", stationPath(jazzStationID), bobToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", base+"/radio-browser-recent", bobToken, nil), http.StatusNotFound)
}

func TestRadioBrowserUnreachable(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	saved := browser.DefaultURL
	browser.DefaultURL = dead.URL
	t.Cleanup(func() { browser.DefaultURL = saved })

	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true},
		func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: radio.Code}), http.StatusOK)

	f.expect(f.do("GET", "/api/radio-browser/search?name=jazz", aliceToken, nil), http.StatusBadGateway)
	f.expect(f.do("GET", "/api/radios/"+itoa(radio.Id)+"/radio/station/"+jazzStationID, aliceToken, nil), http.StatusBadGateway)
}
