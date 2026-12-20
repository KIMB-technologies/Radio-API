package radioserver

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/images"
	"kimb-technologies.eu/radio-api/internal/store"
)

// imageRoute matches the image route of a radio, as the golden files of the full build name it.
var imageRoute = regexp.MustCompile(`(http://[^/"<\s]+)/api/radios/[0-9]+/utils/image/[^"<\s]+`)

// update rewrites the golden files from the current output. Run it only when a change of the legacy output is
// intended: go test ./internal/radioserver -run Golden -update
var update = flag.Bool("update", false, "rewrite the golden files of the legacy output")

// jazzStation is a Radio-Browser station ID of the fake Radio-Browser (see radioBrowserFake).
const jazzStation = "0123456789abcdef0123456789abcdef"

// goldenIDs are the IDs of the items a radio of the golden test holds.
type goldenIDs struct {
	station, proxied, podcast, nc int
}

// populate gives rd the content of the golden test: a favorite category, two stations, a podcast with a
// two-episode feed, a proxied copy of it and a Nextcloud station.
func populate(t *testing.T, f *fixture, rd store.Radio) goldenIDs {
	t.Helper()
	ctx := context.Background()
	cat, err := f.st.CreateCategory(ctx, rd.ID, "Jazz", true)
	if err != nil {
		t.Fatal(err)
	}
	feed := f.host.URL + "/feed2.xml"
	station, err := f.st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation, Name: "Jazz Item", Type: "radio", URL: "https://example.com/jazz-item", CategoryID: &cat.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation, Name: "Radio One", Type: "radio", URL: "https://example.com/one",
	}); err != nil {
		t.Fatal(err)
	}
	podcast, err := f.st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindPodcast, Name: "Show", Type: "rss", URL: feed,
	})
	if err != nil {
		t.Fatal(err)
	}
	proxied, err := f.st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindPodcast, Name: "Proxied", Type: "rss", URL: feed, Proxy: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	nc, err := f.st.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation, Name: "Share", Type: "nc", URL: "https://example.com/share",
	})
	if err != nil {
		t.Fatal(err)
	}
	return goldenIDs{station: station.ID, podcast: podcast.ID, proxied: proxied.ID, nc: nc.ID}
}

// goldenRequest is one request of the golden test. Requests run in order: plays change the recent list and
// the unread state that later requests show.
type goldenRequest struct {
	name string
	path string
	de   bool // German texts
}

// goldenRequests returns the requests for the IDs of one radio.
func goldenRequests(g goldenIDs) []goldenRequest {
	return []goldenRequest{
		{"root-de", "/", true},
		{"root-en", "/", false},
		{"list-stations", "/list?tid=1", false},
		{"list-podcasts-de", "/list?tid=3", true},
		{"list-category", "/list?tid=1&cat=Jazz", false},
		{"list-category-alone", "/list?cat=Jazz", false},
		{"list-unknown-tid", "/list?tid=9", false},
		{"podcast-episodes", fmt.Sprintf("/list?tid=3&id=%d", g.podcast), false},
		{"podcast-proxied", fmt.Sprintf("/list?tid=3&id=%d", g.proxied), false},
		{"podcast-unknown", "/list?tid=3&id=999999", false},
		{"station-info", fmt.Sprintf("/?sSearchtype=3&Search=%d", g.station), false},
		{"station-play", fmt.Sprintf("/?sSearchtype=3&Search=%d&play", g.station), false},
		{"episode-info", fmt.Sprintf("/?sSearchtype=3&Search=%dX2", g.podcast), false},
		{"episode-play", fmt.Sprintf("/?sSearchtype=5&Search=%dX1&play", g.podcast), false},
		{"podcast-after-play", fmt.Sprintf("/list?tid=3&id=%d", g.podcast), false},
		{"search-missing-station", "/?sSearchtype=3&Search=999999", false},
		{"search-error", "/?sSearchtype=3&Search=zzz", false},
		{"nc-station", fmt.Sprintf("/?sSearchtype=3&Search=%d", g.nc), false},
		{"browse-overview", "/radio-browser?by=none&term=none", false},
		{"browse-menu-countries-de", "/radio-browser?by=countries&term=none", true},
		{"browse-states", "/radio-browser?by=countries&term=Germany", false},
		{"browse-tags", "/radio-browser?by=tags&term=jazz", false},
		{"browse-tags-page2", "/radio-browser?by=tags&term=jazz&offset=50", false},
		{"browse-topclick", "/radio-browser?by=topclick&term=none", false},
		{"browse-country-all", "/radio-browser?by=country-all&term=Germany", false},
		{"browse-invalid", "/radio-browser?by=bogus&term=x", false},
		{"browse-play-by-id", "/?sSearchtype=3&Search=" + jazzStation + "&play", false},
		{"recent", "/recent", false},
		{"recent-de", "/recent", true},
		{"list-no-tid", "/list", false},
		{"list-empty-category", "/list?tid=1&cat=", false},
		{"list-empty-category-alone", "/list?cat=", false},
		{"list-podcasts-in-category", "/list?tid=3&cat=Jazz", false},
		{"list-all-category", "/list?cat=Jazz&tid=", false},
		{"podcast-proxied-after-play", fmt.Sprintf("/list?tid=3&id=%d", g.proxied), false},
		{"episode-play-proxied", fmt.Sprintf("/?sSearchtype=5&Search=%dX2&play", g.proxied), false},
		{"episode-play-unknown", fmt.Sprintf("/?sSearchtype=3&Search=%dX9&play", g.podcast), false},
		{"episode-number-zero", fmt.Sprintf("/?sSearchtype=3&Search=%dX0", g.podcast), false},
		{"station-play-nc", fmt.Sprintf("/?sSearchtype=3&Search=%d&play", g.nc), false},
		{"browse-menu-invalid", "/radio-browser?by=bogus&term=none", false},
		{"browse-menu-topvote", "/radio-browser?by=topvote&term=none", false},
		{"browse-countries-page2", "/radio-browser?by=countries&term=none&offset=50", false},
		{"browse-states-page2", "/radio-browser?by=countries&term=Germany&offset=50", false},
		{"browse-country-all-page2", "/radio-browser?by=country-all&term=Germany&offset=50", false},
		{"browse-bad-offset", "/radio-browser?by=tags&term=jazz&offset=abc", false},
		{"browse-play-after-browse", "/?sSearchtype=3&Search=" + jazzStation + "&play", false},
		{"browse-upstream-tags", "/radio-browser?by=tags&term=broken", false},
		{"browse-upstream-states", "/radio-browser?by=countries&term=Broken", false},
		{"browse-upstream-country-all", "/radio-browser?by=country-all&term=Broken", false},
		{"episode-play-zero-padded", fmt.Sprintf("/?sSearchtype=3&Search=0%dX1&play", g.podcast), false},
	}
}

// TestLegacyOutputGolden records the legacy output of the Radio-API routes for an XML radio (MAC) and a JSON
// radio (R-ID). The files in testdata/golden are the output of the protocol before the views of the service
// were used; a change of them is a change of the legacy output.
func TestLegacyOutputGolden(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rid := testRID
	jsonRadio, err := f.st.RegisterRadio(ctx, nil, &rid)
	if err != nil {
		t.Fatal(err)
	}

	radios := []struct {
		prefix string
		rd     store.Radio
		header map[string]string
	}{
		{"xml", f.radio, nil},
		{"json", jsonRadio, jsonAuth(testRID)},
	}
	for _, r := range radios {
		g := populate(t, f, r.rd)
		for _, req := range goldenRequests(g) {
			path := req.path
			header := map[string]string{}
			for k, v := range r.header {
				header[k] = v
			}
			if r.header == nil {
				// XML radios identify by MAC in the query.
				sep := "?"
				if strings.Contains(path, "?") {
					sep = "&"
				}
				path += sep + "mac=" + testMAC
			}
			if req.de {
				header["Accept-Language"] = "de-DE,de;q=0.9"
			}
			rec := f.do(path, header)
			// The fake host has a random port, a radio a random GUI-Code and a random utility token: the golden
			// files name them fixed.
			body := strings.ReplaceAll(rec.Body.String(), f.host.URL, "http://host.test")
			body = strings.ReplaceAll(body, r.rd.Code, "GUI-CODE")
			body = strings.ReplaceAll(body, r.rd.RadioToken, "RADIO-TOKEN")
			if !images.Available {
				// The minimal build has no image route: an entry without a logo gets the default image, as the
				// legacy app gave it. The golden files hold the full build's links, where that entry links the route.
				body = imageRoute.ReplaceAllString(body, "${1}/logo-default.png")
			}
			got := fmt.Sprintf("HTTP %d %s\n%s", rec.Code, rec.Header().Get("Content-Type"), body)
			checkGolden(t, filepath.Join("testdata", "golden", r.prefix+"-"+req.name+".txt"), got)
		}
	}
}

// checkGolden compares got with the golden file, or writes it with -update.
func checkGolden(t *testing.T, file, got string) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("golden file %s: %v (run with -update to write it)", file, err)
	}
	expected := string(want)
	if !images.Available {
		expected = imageRoute.ReplaceAllString(expected, "${1}/logo-default.png")
	}
	if expected != got {
		t.Errorf("%s differs from the legacy output:\nwant: %.400s\n got: %.400s", file, expected, got)
	}
}
