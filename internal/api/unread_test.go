package api

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// TestEpisodeFinishedFollowsPlayback checks the started/finished rules of the legacy UnRead class: a played
// episode is finished, and reverted to unread when its podcast's episode list is shown, or when another
// episode of the podcast is played, within two minutes. Other requests leave it finished.
func TestEpisodeFinishedFollowsPlayback(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true, CacheExpire: time.Minute},
		func() time.Time { return f.now })
	srv := audioServer(t)

	base := "/api/radios/" + itoa(radio.Id)
	pod := expectJSON[Item](f, f.do("POST", base+"/items", adminToken, ItemInput{
		Kind: "podcast", Name: "Show", Url: srv.URL + "/feed.xml", Type: "rss",
	}), http.StatusCreated)
	station := expectJSON[Item](f, f.do("POST", base+"/items", adminToken, ItemInput{
		Kind: "station", Name: "Radio", Url: "https://example.com/stream", Type: "radio",
	}), http.StatusCreated)
	podcastView := base + "/radio/podcast/" + itoa(pod.Id)
	episodeID := func(n int) string { return fmt.Sprintf("%dX%d", pod.Id, n) }
	episodes := base + "/items/" + itoa(pod.Id) + "/episodes"

	// play starts an episode through its detail view.
	play := func(n int) {
		f.expect(f.do("GET", base+"/radio/episodes/"+episodeID(n), adminToken, nil), http.StatusOK)
	}
	// finished lists the finished state of the episodes of the podcast view; the request itself counts as
	// another request, as the view of the episode list does.
	// The list puts unread episodes first, so the states are read by episode ID, in episode order.
	finished := func() []bool {
		list := expectJSON[RadioList](f, f.do("GET", podcastView, adminToken, nil), http.StatusOK)
		byID := map[string]bool{}
		for _, e := range list.Items {
			if e.Id == nil || e.Unread == nil {
				t.Fatalf("entry %+v has no episode state", e)
			}
			byID[*e.Id] = !*e.Unread
		}
		return []bool{byID[episodeID(1)], byID[episodeID(2)]}
	}
	check := func(step string, got, want []bool) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s: finished = %v, want %v", step, got, want)
		}
	}

	// Played, then nothing else for more than two minutes: finished.
	play(1)
	f.now = f.now.Add(3 * time.Minute)
	check("played and idle", finished(), []bool{true, false})

	// Played again within the window keeps the window of the first play, so it closes 2 minutes after it.
	play(2)
	f.now = f.now.Add(time.Minute)
	play(2)
	f.now = f.now.Add(90 * time.Second)
	check("replay keeps first window", finished(), []bool{true, true})

	// A station detail does not revert a started episode; the store shows the state without a list request.
	storeFinished := func(url string) bool {
		t.Helper()
		done, err := f.st.IsFinished(context.Background(), radio.Id, url)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	f.expect(f.do("PUT", episodes+"/1/finished", adminToken, EpisodeFinished{Finished: false}), http.StatusNoContent)
	play(1)
	f.expect(f.do("GET", base+"/radio/station/"+itoa(station.Id), adminToken, nil), http.StatusOK)
	if !storeFinished(srv.URL + "/a.mp3") {
		t.Fatal("a station detail reverted the started episode")
	}

	// Showing the episode list of the podcast reverts its started episode to unread.
	check("list reverts started episode", finished(), []bool{false, true})

	// Playing another episode of the same podcast within the window reverts the started one. An episode that
	// is read already is not started, so episode 2 is set to unread first.
	f.expect(f.do("PUT", episodes+"/2/finished", adminToken, EpisodeFinished{Finished: false}), http.StatusNoContent)
	play(1)
	play(2)
	if storeFinished(srv.URL+"/a.mp3") || !storeFinished(srv.URL+"/b.mp3") {
		t.Fatal("playing episode 2 did not revert episode 1")
	}
	check("list reverts episode 2", finished(), []bool{false, false})

	// A manual change within the window is kept and does not revert.
	play(1)
	f.expect(f.do("PUT", episodes+"/1/finished", adminToken, EpisodeFinished{Finished: true}), http.StatusNoContent)
	check("manual change kept", finished(), []bool{true, false})
}
