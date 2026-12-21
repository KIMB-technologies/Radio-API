package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/images"
)

// ownStreamsList is the list of own streams that the tests serve as STREAM_JSON.
const ownStreamsList = `[
	{"name":"Zeta live","url":"https://stream.test/zeta.m3u","live":true,"proxy":false},
	{"name":"Alpha file","url":"https://stream.test/alpha.mp3","live":false,"logo":"https://stream.test/alpha.png"}
]`

// ownStreamsServer serves the list as a JSON file, as a server of the admin would.
func ownStreamsServer(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/streams.json"
}

// TestOwnStreamsInTheViews checks the own streams in the views of a radio: the Stream directory, the list with
// stations and episodes without a number, the detail of each, that they are not put in Recent, and the stream
// and logo routes of this server.
func TestOwnStreamsInTheViews(t *testing.T) {
	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, CacheExpire: time.Minute,
		OwnStreams: ownStreamsServer(t, ownStreamsList)}, func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: radio.Code}), http.StatusOK)
	base := "/api/radios/" + itoa(radio.Id)
	view := base + "/radio"

	root := expectJSON[RadioList](f, f.do("GET", view, aliceToken, nil), http.StatusOK)
	found := false
	for _, e := range root.Items {
		if e.Type == RadioEntryTypeDir && e.Name == "Stream" {
			found = true
			if e.Url != base+"/radio/own-streams" {
				t.Errorf("Stream directory links to %q", e.Url)
			}
		}
	}
	if !found {
		t.Error("the start page has no Stream directory")
	}

	list := expectJSON[RadioList](f, f.do("GET", base+"/radio/own-streams", aliceToken, nil), http.StatusOK)
	if len(list.Items) != 2 {
		t.Fatalf("own streams = %d entries, want 2", len(list.Items))
	}
	// the episode (not live) sorts last, by order in JSON
	st, ep := list.Items[0], list.Items[1]
	if ep.Type != RadioEntryTypeEpisode || ep.Id == nil || *ep.Id != "2" || ep.Name != "Alpha file" {
		t.Errorf("not live = %+v, want episode 2 without a number", ep)
	}
	if st.Type != RadioEntryTypeStation || st.Id == nil || *st.Id != "1" || st.Name != "Zeta live" {
		t.Errorf("live = %+v, want station 2", st)
	}
	if ep.Url != base+"/radio/station/2" || st.Url != base+"/radio/station/1" {
		t.Errorf("urls = %q, %q; want the detail of each stream", ep.Url, st.Url)
	}

	// the detail of a live stream is a station, of one that is not live an episode
	detail := expectJSON[map[string]any](f, f.do("GET", base+"/radio/station/1", aliceToken, nil), http.StatusOK)
	if detail["type"] != "station" || detail["id"] != "1" || detail["previous"] != base+"/radio/own-streams" {
		t.Errorf("live detail = %v", detail)
	}
	if detail["stream"] != "https://stream.test/zeta.m3u" {
		t.Errorf("live detail stream = %v; want its URL (not proxied)", detail["stream"])
	}
	detail = expectJSON[map[string]any](f, f.do("GET", base+"/radio/station/2", aliceToken, nil), http.StatusOK)
	if detail["type"] != "episode" || detail["id"] != "2" || detail["podcast_name"] != "Alpha file" {
		t.Errorf("episode detail = %v", detail)
	}
	if detail["stream"] != "https://stream.test/alpha.mp3" {
		t.Errorf("episode detail stream = %v; want its URL (not proxied)", detail["stream"])
	}

	// neither was put in Recent
	recent := expectJSON[RadioList](f, f.do("GET", view+"/recent", aliceToken, nil), http.StatusOK)
	if len(recent.Items) != 0 {
		t.Errorf("recent = %v, want none after playing own streams", recent.Items)
	}

	// the stream route redirects a stream that is not proxied, and answers 404 for an unknown one
	rec := f.do("GET", base+"/utils/stream/2", aliceToken, nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://stream.test/alpha.mp3" {
		t.Errorf("stream 2 = %d to %q, want 302 to its URL", rec.Code, rec.Header().Get("Location"))
	}
	f.expect(f.do("GET", base+"/utils/stream/3", aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", base+"/utils/stream/999", aliceToken, nil), http.StatusNotFound)

	// the logo of an own stream: the image route, which is the outside logo when the cache is off
	if !images.Available {
		t.Skip("the minimal build has no image route")
	}
	rec = f.do("GET", base+"/utils/image/2", aliceToken, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "https://stream.test/alpha.png" {
		t.Errorf("image of own stream 2 = %d to %q, want 303 to its logo", rec.Code, rec.Header().Get("Location"))
	}
}

// TestOwnStreamsOff checks that with STREAM_JSON off there is no Stream directory, an empty list and no own stream
// to play.
func TestOwnStreamsOff(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: radio.Code}), http.StatusOK)
	base := "/api/radios/" + itoa(radio.Id)

	root := expectJSON[RadioList](f, f.do("GET", base+"/radio", aliceToken, nil), http.StatusOK)
	for _, e := range root.Items {
		if strings.EqualFold(e.Name, "Stream") {
			t.Errorf("start page has a Stream directory with STREAM_JSON off: %+v", e)
		}
	}
	list := expectJSON[RadioList](f, f.do("GET", base+"/radio/own-streams", aliceToken, nil), http.StatusOK)
	if len(list.Items) != 0 {
		t.Errorf("own streams with STREAM_JSON off = %v, want none", list.Items)
	}
	f.expect(f.do("GET", base+"/utils/stream/1", aliceToken, nil), http.StatusNotFound)
}

// TestOwnStreamsByEpisodeRoute checks that the episode route answers an own stream ID like the station route:
// the one that is not live as an episode, the live one as a station. A podcast-style ID that is not an own stream
// is not an episode, and an own stream that is not in the list is not found.
func TestOwnStreamsByEpisodeRoute(t *testing.T) {
	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, CacheExpire: time.Minute,
		OwnStreams: ownStreamsServer(t, ownStreamsList)}, func() time.Time { return f.now })
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: radio.Code}), http.StatusOK)
	base := "/api/radios/" + itoa(radio.Id)

	ep := expectJSON[map[string]any](f, f.do("GET", base+"/radio/episodes/2", aliceToken, nil), http.StatusOK)
	if ep["type"] != "episode" || ep["id"] != "2" || ep["podcast_name"] != "Alpha file" || ep["stream"] != "https://stream.test/alpha.mp3" {
		t.Errorf("episode 2 = %v, want the own stream as an episode", ep)
	}
	if ep["previous"] != base+"/radio/own-streams" {
		t.Errorf("episode 2 previous = %v", ep["previous"])
	}
	st := expectJSON[map[string]any](f, f.do("GET", base+"/radio/episodes/1", aliceToken, nil), http.StatusOK)
	if st["type"] != "station" || st["id"] != "1" || st["stream"] != "https://stream.test/zeta.m3u" {
		t.Errorf("episodes/1 = %v, want the live own stream as a station", st)
	}
	// the same answer from the station route
	stStation := expectJSON[map[string]any](f, f.do("GET", base+"/radio/station/1", aliceToken, nil), http.StatusOK)
	if stStation["type"] != st["type"] || stStation["stream"] != st["stream"] {
		t.Errorf("episodes/1 = %v and station/1 = %v differ", st, stStation)
	}

	f.expect(f.do("GET", base+"/radio/episodes/999", aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", base+"/radio/episodes/1000", aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("GET", base+"/radio/episodes/0", aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("GET", base+"/radio/episodes/2X0", aliceToken, nil), http.StatusBadRequest)
}

// TestCookieAuthOnAPI checks that the login cookie alone is accepted by the JSON API, as the spec says for the
// protected operations: the Web UI and audio elements send no Authorization header.
func TestCookieAuthOnAPI(t *testing.T) {
	f := newFixture(t)
	f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")

	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.AddCookie(&http.Cookie{Name: tokenCookie, Value: aliceToken})
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/me with the login cookie only = %d %s, want 200", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.AddCookie(&http.Cookie{Name: tokenCookie, Value: "not-a-token"})
	rec = httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("/api/me with an unknown cookie = %d, want 401", rec.Code)
	}
}
