package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// feedXML is an RSS feed with two episodes; the two %s are the enclosure URLs.
const feedXML = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>My Show</title>
<item><title>Episode A</title><enclosure url="%s" type="audio/mpeg"/></item>
<item><title>Episode B</title><enclosure url="%s" type="audio/mpeg"/></item>
</channel></rss>`

// audioServer serves podcast feeds, audio files and a redirect, like a remote podcast host.
func audioServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/feed.xml":
			fmt.Fprintf(w, feedXML, base+"/a.mp3", base+"/b.mp3")
		case "/feed-redirect.xml":
			fmt.Fprintf(w, feedXML, base+"/redirect", base+"/b.mp3")
		case "/a.mp3":
			fmt.Fprint(w, "AUDIO-A")
		case "/b.mp3":
			fmt.Fprint(w, "AUDIO-B")
		case "/redirect":
			http.Redirect(w, r, "/b.mp3", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// expectJSON checks the status of rec and decodes its body.
func expectJSON[T any](f *fixture, rec *httptest.ResponseRecorder, want int) T {
	f.t.Helper()
	f.expect(rec, want)
	return decode[T](f.t, rec)
}

func TestRadioItemsAPI(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	f.register("bob", "bob-secret-1")
	aliceToken := f.login("alice", "alice-secret")
	bobToken := f.login("bob", "bob-secret-1")
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: radio.Code}), http.StatusOK)
	base := "/api/radios/" + itoa(radio.Id)

	// Radios of other users are not revealed, and anonymous access is refused.
	f.expect(f.do("GET", base+"/items", bobToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", base+"/categories", bobToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", base+"/items", "", nil), http.StatusUnauthorized)

	news := expectJSON[Category](f, f.do("POST", base+"/categories", aliceToken, CategoryInput{Name: "News"}), http.StatusCreated)
	if cats := expectJSON[[]Category](f, f.do("GET", base+"/categories", aliceToken, nil), http.StatusOK); len(cats) != 1 {
		t.Errorf("categories = %+v, want one", cats)
	}

	station := expectJSON[Item](f, f.do("POST", base+"/items", aliceToken, ItemInput{
		Kind: "station", Name: "Radio One", Url: "https://example.com/one.mp3", Type: "radio", CategoryId: &news.Id,
	}), http.StatusCreated)
	if station.CategoryId == nil || *station.CategoryId != news.Id {
		t.Errorf("station category = %v, want %d", station.CategoryId, news.Id)
	}

	// Invalid items are rejected, a station cannot be a podcast and an unknown kind is refused in lists.
	f.expect(f.do("POST", base+"/items", aliceToken, ItemInput{Kind: "station", Name: "Bad", Url: "https://example.com/x", Type: "rss"}), http.StatusBadRequest)
	f.expect(f.do("POST", base+"/items", aliceToken, ItemInput{Kind: "video", Name: "Bad", Url: "https://example.com/x", Type: "radio"}), http.StatusBadRequest)
	f.expect(f.do("GET", base+"/items?kind=video", aliceToken, nil), http.StatusBadRequest)
	if podcasts := expectJSON[[]Item](f, f.do("GET", base+"/items?kind=podcast", aliceToken, nil), http.StatusOK); len(podcasts) != 0 {
		t.Errorf("podcasts = %+v, want none", podcasts)
	}
	if all := expectJSON[[]Item](f, f.do("GET", base+"/items", aliceToken, nil), http.StatusOK); len(all) != 1 {
		t.Errorf("items = %+v, want one", all)
	}

	// The kind of an item cannot change; other fields can.
	f.expect(f.do("PUT", base+"/items/"+itoa(station.Id), aliceToken, ItemInput{
		Kind: "podcast", Name: "Radio One", Url: "https://example.com/one.mp3", Type: "rss",
	}), http.StatusBadRequest)
	renamed := expectJSON[Item](f, f.do("PUT", base+"/items/"+itoa(station.Id), aliceToken, ItemInput{
		Kind: "station", Name: "Radio Uno", Url: "https://example.com/one.mp3", Type: "radio",
	}), http.StatusOK)
	if renamed.Name != "Radio Uno" {
		t.Errorf("renamed item = %+v", renamed)
	}

	// Deleting a category keeps its stations, which lose the category.
	f.expect(f.do("DELETE", base+"/categories/"+itoa(news.Id), aliceToken, nil), http.StatusNoContent)
	kept := expectJSON[Item](f, f.do("GET", base+"/items/"+itoa(station.Id), aliceToken, nil), http.StatusOK)
	if kept.Name != "Radio Uno" || kept.CategoryId != nil {
		t.Errorf("item after category delete = %+v", kept)
	}
	f.expect(f.do("DELETE", base+"/items/"+itoa(station.Id), aliceToken, nil), http.StatusNoContent)
	f.expect(f.do("GET", base+"/items/"+itoa(station.Id), aliceToken, nil), http.StatusNotFound)
}

func TestMergeAPI(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	f.register("bob", "bob-secret-1")
	aliceToken := f.login("alice", "alice-secret")
	bobToken := f.login("bob", "bob-secret-1")
	mine := f.createRadio(adminToken, mac1, rid1, nil)
	other := f.createRadio(adminToken, mac2, rid2, nil)
	foreign := f.createRadio(adminToken, mac3, "FOREIGN123", nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: mine.Code}), http.StatusOK)
	merge := "/api/radios/" + itoa(mine.Id) + "/merge"

	if status := expectJSON[MergeStatus](f, f.do("GET", merge, aliceToken, nil), http.StatusOK); status.TargetCode != nil {
		t.Errorf("initial merge = %+v, want none", status)
	}
	f.expect(f.do("PUT", merge, aliceToken, MergeInput{TargetCode: "Zabcd"}), http.StatusBadRequest)
	f.expect(f.do("GET", merge, bobToken, nil), http.StatusNotFound)

	// The target must be a radio of the same user: unclaimed radios and radios of others answer like an unknown code.
	f.expect(f.do("PUT", merge, aliceToken, MergeInput{TargetCode: other.Code}), http.StatusBadRequest)
	f.expect(f.do("POST", "/api/radios/claim", bobToken, Claim{Code: foreign.Code}), http.StatusOK)
	f.expect(f.do("PUT", merge, aliceToken, MergeInput{TargetCode: foreign.Code}), http.StatusBadRequest)
	// Admins may merge onto any radio.
	f.expect(f.do("PUT", merge, adminToken, MergeInput{TargetCode: foreign.Code}), http.StatusOK)
	f.expect(f.do("DELETE", merge, adminToken, nil), http.StatusNoContent)

	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: other.Code}), http.StatusOK)

	f.expect(f.do("PUT", merge, aliceToken, MergeInput{TargetCode: other.Code}), http.StatusOK)
	status := expectJSON[MergeStatus](f, f.do("GET", merge, aliceToken, nil), http.StatusOK)
	if status.TargetCode == nil || *status.TargetCode != other.Code || status.TargetId == nil || *status.TargetId != other.Id {
		t.Errorf("merge = %+v, want %s with id %d", status, other.Code, other.Id)
	}

	f.expect(f.do("DELETE", merge, aliceToken, nil), http.StatusNoContent)
	if status := expectJSON[MergeStatus](f, f.do("GET", merge, aliceToken, nil), http.StatusOK); status.TargetCode != nil {
		t.Errorf("merge after delete = %+v, want none", status)
	}
	f.expect(f.do("DELETE", merge, aliceToken, nil), http.StatusNotFound)
}

func TestPodcastsAndPlay(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: radio.Code}), http.StatusOK)
	base := "/api/radios/" + itoa(radio.Id)
	srv := audioServer(t)

	plain := expectJSON[Item](f, f.do("POST", base+"/items", aliceToken, ItemInput{
		Kind: "podcast", Name: "Show", Url: srv.URL + "/feed.xml", Type: "rss",
	}), http.StatusCreated)
	redirected := expectJSON[Item](f, f.do("POST", base+"/items", aliceToken, ItemInput{
		Kind: "podcast", Name: "Redirected", Url: srv.URL + "/feed-redirect.xml", Type: "rss", FinalUrl: boolPtr(true),
	}), http.StatusCreated)
	station := expectJSON[Item](f, f.do("POST", base+"/items", aliceToken, ItemInput{
		Kind: "station", Name: "Radio", Url: "https://example.com/stream", Type: "radio",
	}), http.StatusCreated)
	nc := expectJSON[Item](f, f.do("POST", base+"/items", aliceToken, ItemInput{
		Kind: "station", Name: "Share", Url: "https://example.com/share", Type: "nc",
	}), http.StatusCreated)

	pod := base + "/items/" + itoa(plain.Id)
	redirectPod := base + "/items/" + itoa(redirected.Id)

	// Feeds from local addresses are refused unless PROXY_LOCAL_RANGE allows them.
	f.expect(f.do("GET", pod+"/episodes", aliceToken, nil), http.StatusBadGateway)

	// Same API with PROXY_LOCAL_RANGE=true.
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true, CacheExpire: time.Minute},
		func() time.Time { return f.now })

	list := expectJSON[Episodes](f, f.do("GET", pod+"/episodes", aliceToken, nil), http.StatusOK)
	if list.Title != "My Show" || len(list.Episodes) != 2 || list.Episodes[0].Id != 1 ||
		list.Episodes[0].Title != "Episode A" || list.Episodes[0].Finished {
		t.Fatalf("episodes = %+v", list)
	}
	f.expect(f.do("PUT", pod+"/episodes/1/finished", aliceToken, EpisodeFinished{Finished: true}), http.StatusNoContent)
	list = expectJSON[Episodes](f, f.do("GET", pod+"/episodes", aliceToken, nil), http.StatusOK)
	if !list.Episodes[0].Finished || list.Episodes[1].Finished {
		t.Errorf("finished state = %+v", list.Episodes)
	}

	// A plain podcast redirects to the enclosure of the episode.
	rec := f.do("GET", pod+"/episodes/2/play", aliceToken, nil)
	f.expect(rec, http.StatusFound)
	if got := rec.Header().Get("Location"); got != srv.URL+"/b.mp3" {
		t.Errorf("episode 2 location = %q", got)
	}

	// A final_url podcast redirects to where the enclosure finally resolves.
	rec = f.do("GET", redirectPod+"/episodes/1/play", aliceToken, nil)
	f.expect(rec, http.StatusFound)
	if got := rec.Header().Get("Location"); got != srv.URL+"/b.mp3" {
		t.Errorf("final url location = %q", got)
	}

	// A proxied podcast streams the audio through the server.
	f.expect(f.do("PUT", pod, aliceToken, ItemInput{
		Kind: "podcast", Name: "Show", Url: srv.URL + "/feed.xml", Type: "rss", Proxy: boolPtr(true),
	}), http.StatusOK)
	rec = f.do("GET", pod+"/episodes/1/play", aliceToken, nil)
	f.expect(rec, http.StatusOK)
	if got := rec.Body.String(); got != "AUDIO-A" {
		t.Errorf("proxied body = %q", got)
	}

	// Stations: redirect to the stream; Nextcloud stations are not supported yet.
	rec = f.do("GET", base+"/items/"+itoa(station.Id)+"/play", aliceToken, nil)
	f.expect(rec, http.StatusFound)
	if got := rec.Header().Get("Location"); got != "https://example.com/stream" {
		t.Errorf("station location = %q", got)
	}
	f.expect(f.do("GET", base+"/items/"+itoa(nc.Id)+"/play", aliceToken, nil), http.StatusNotImplemented)

	// Kind mismatches and unknown episodes.
	f.expect(f.do("GET", base+"/items/"+itoa(plain.Id)+"/play", aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("GET", base+"/items/"+itoa(station.Id)+"/episodes", aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("GET", pod+"/episodes/3/play", aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("PUT", pod+"/episodes/3/finished", aliceToken, EpisodeFinished{Finished: true}), http.StatusNotFound)
}
