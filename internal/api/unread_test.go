package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// TestEpisodeFinishedFollowsPlayback checks the started/finished rules of the legacy UnRead class:
// a played episode becomes finished when no other request of the radio comes in within two minutes.
func TestEpisodeFinishedFollowsPlayback(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	radio := f.createRadio(adminToken, mac1, rid1, nil)
	f.h = newServer(f.st, Options{TokenExpire: 2 * time.Hour, AllowRegister: true, ProxyLocalRange: true, CacheExpire: time.Minute},
		func() time.Time { return f.now })
	srv := audioServer(t)

	base := "/api/radios/" + itoa(radio.Id)
	pod := expectJSON[Item](f, f.do("POST", base+"/items", adminToken, ItemInput{
		Kind: "podcast", Name: "Show", Url: srv.URL + "/feed.xml", Type: "rss",
	}), http.StatusCreated)
	station := expectJSON[Item](f, f.do("POST", base+"/items", adminToken, ItemInput{
		Kind: "station", Name: "Radio", Url: "https://example.com/stream", Type: "radio",
	}), http.StatusCreated)
	episodes := base + "/items/" + itoa(pod.Id) + "/episodes"

	play := func(n int) {
		f.expect(f.do("GET", episodes+"/"+itoa(n)+"/play", adminToken, nil), http.StatusFound)
	}
	// finished lists the finished state of the episodes; the request itself counts as another request.
	finished := func() []bool {
		list := expectJSON[Episodes](f, f.do("GET", episodes, adminToken, nil), http.StatusOK)
		out := make([]bool, 0, len(list.Episodes))
		for _, ep := range list.Episodes {
			out = append(out, ep.Finished)
		}
		return out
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

	// Another request within the window of a played episode reverts it to unread.
	f.expect(f.do("PUT", episodes+"/1/finished", adminToken, EpisodeFinished{Finished: false}), http.StatusNoContent)
	play(1)
	f.expect(f.do("GET", base+"/items/"+itoa(station.Id)+"/play", adminToken, nil), http.StatusFound)
	f.now = f.now.Add(3 * time.Minute)
	check("other request reverts", finished(), []bool{false, true})

	// A manual change within the window is kept and does not revert.
	play(1)
	f.expect(f.do("PUT", episodes+"/1/finished", adminToken, EpisodeFinished{Finished: true}), http.StatusNoContent)
	check("manual change kept", finished(), []bool{true, true})
}
