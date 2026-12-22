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

	view := base + "/radio/podcast/" + itoa(plain.Id)
	episode := func(item Item, n int) string {
		return fmt.Sprintf("%s/radio/episodes/%dX%d", base, item.Id, n)
	}

	// The views are GET only; another method falls through to the not-found answer.
	f.expect(f.do("POST", view, aliceToken, nil), http.StatusNotFound)

	// Feeds from local addresses are refused unless PROXY_LOCAL_RANGE allows them.
	f.expect(f.do("GET", view, aliceToken, nil), http.StatusBadGateway)

	// Same API with PROXY_LOCAL_RANGE=true.
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true, CacheExpire: time.Minute},
		func() time.Time { return f.now })

	list := expectJSON[RadioList](f, f.do("GET", view, aliceToken, nil), http.StatusOK)
	if list.Previous != base+"/radio/podcasts" || len(list.Items) != 2 ||
		list.Items[0].Name != "Episode A" || list.Items[0].Id == nil || *list.Items[0].Id != fmt.Sprintf("%dX1", plain.Id) ||
		list.Items[0].Unread == nil || !*list.Items[0].Unread {
		t.Fatalf("episodes = %+v", list)
	}
	f.expect(f.do("PUT", base+"/items/"+itoa(plain.Id)+"/episodes/1/finished", aliceToken, EpisodeFinished{Finished: true}), http.StatusNoContent)
	// Unread episodes sort first, so the finished episode 1 is the second entry now.
	list = expectJSON[RadioList](f, f.do("GET", view, aliceToken, nil), http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].Id == nil || *list.Items[0].Id != fmt.Sprintf("%dX2", plain.Id) ||
		list.Items[0].Unread == nil || !*list.Items[0].Unread ||
		list.Items[1].Unread == nil || *list.Items[1].Unread {
		t.Errorf("unread state = %+v", list.Items)
	}

	// An episode gives its stream: the enclosure of the feed, or the final address of a redirecting feed.
	ep := expectJSON[RadioEpisode](f, f.do("GET", episode(plain, 2), aliceToken, nil), http.StatusOK)
	if ep.Stream != srv.URL+"/b.mp3" || ep.EpisodeName != "Episode B" {
		t.Errorf("episode 2 = %+v", ep)
	}
	ep = expectJSON[RadioEpisode](f, f.do("GET", episode(redirected, 1), aliceToken, nil), http.StatusOK)
	if ep.Stream != srv.URL+"/b.mp3" {
		t.Errorf("final url stream = %q", ep.Stream)
	}

	// A proxied podcast gives a path on this server instead; the audio itself is served by the Radio-API.
	f.expect(f.do("PUT", base+"/items/"+itoa(plain.Id), aliceToken, ItemInput{
		Kind: "podcast", Name: "Show", Url: srv.URL + "/feed.xml", Type: "rss", Proxy: boolPtr(true),
	}), http.StatusOK)
	ep = expectJSON[RadioEpisode](f, f.do("GET", episode(plain, 1), aliceToken, nil), http.StatusOK)
	if want := fmt.Sprintf("/api/radios/%d/utils/stream/%dX1", radio.Id, plain.Id); ep.Stream != want {
		t.Errorf("proxied stream = %q", ep.Stream)
	}

	// Stations: the detail gives the stream; Nextcloud stations are shown too (their stream is not supported yet).
	st := expectJSON[RadioStation](f, f.do("GET", base+"/radio/station/"+itoa(station.Id), aliceToken, nil), http.StatusOK)
	if st.Stream != "https://example.com/stream" || st.Name != "Radio" {
		t.Errorf("station = %+v", st)
	}
	f.expect(f.do("GET", base+"/radio/station/"+itoa(nc.Id), aliceToken, nil), http.StatusOK)

	// Kind mismatches and unknown or malformed IDs.
	f.expect(f.do("GET", base+"/radio/station/"+itoa(plain.Id), aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", base+"/radio/podcast/"+itoa(station.Id), aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", episode(plain, 3), aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", fmt.Sprintf("%s/radio/episodes/%dX1", base, station.Id), aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", base+"/radio/episodes/1-1", aliceToken, nil), http.StatusBadRequest)
	f.expect(f.do("PUT", base+"/items/"+itoa(plain.Id)+"/episodes/3/finished", aliceToken, EpisodeFinished{Finished: true}), http.StatusNotFound)
}

// TestAdminMergeAcrossUsers checks a merge an admin made between radios of two users: the merged radio shows and
// plays the stations of the target through its own routes, its user cannot edit them, and the target's user can.
func TestAdminMergeAcrossUsers(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	f.register("alice", "alice-secret")
	f.register("bob", "bob-secret-1")
	aliceToken := f.login("alice", "alice-secret")
	bobToken := f.login("bob", "bob-secret-1")
	shared := f.createRadio(adminToken, mac1, rid1, nil)
	target := f.createRadio(adminToken, mac2, rid2, nil)
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: shared.Code}), http.StatusOK)
	f.expect(f.do("POST", "/api/radios/claim", bobToken, Claim{Code: target.Code}), http.StatusOK)
	targetBase := "/api/radios/" + itoa(target.Id)
	sharedBase := "/api/radios/" + itoa(shared.Id)
	station := expectJSON[Item](f, f.do("POST", targetBase+"/items", bobToken, ItemInput{
		Kind: "station", Name: "Bob FM", Url: "https://example.com/bob.mp3", Type: "radio",
	}), http.StatusCreated)

	f.expect(f.do("PUT", sharedBase+"/merge", adminToken, MergeInput{TargetCode: target.Code}), http.StatusOK)

	items := expectJSON[[]Item](f, f.do("GET", sharedBase+"/items", aliceToken, nil), http.StatusOK)
	if len(items) != 1 || items[0].Id != station.Id {
		t.Fatalf("items of the merged radio = %+v, want the station of the target", items)
	}
	rec := f.do("GET", sharedBase+"/utils/stream/"+itoa(station.Id), aliceToken, nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != station.Url {
		t.Fatalf("stream through the merged radio = %d %q, want a redirect to %s", rec.Code, rec.Header().Get("Location"), station.Url)
	}
	// only the user of the target edits; the merged radio's user cannot, through either radio
	f.expect(f.do("POST", sharedBase+"/items", aliceToken, ItemInput{Kind: "station", Name: "X", Url: "https://example.com/x", Type: "radio"}), http.StatusConflict)
	f.expect(f.do("DELETE", targetBase+"/items/"+itoa(station.Id), aliceToken, nil), http.StatusNotFound)
	f.expect(f.do("DELETE", sharedBase+"/items/"+itoa(station.Id), aliceToken, nil), http.StatusConflict)
	f.expect(f.do("PUT", targetBase+"/items/"+itoa(station.Id), bobToken, ItemInput{
		Kind: "station", Name: "Bob FM 2", Url: "https://example.com/bob.mp3", Type: "radio",
	}), http.StatusOK)
}
