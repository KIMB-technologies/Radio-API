package radioserver

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/media/images"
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
	category, station, proxied, podcast, nc int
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
	return goldenIDs{category: cat.ID, station: station.ID, podcast: podcast.ID, proxied: proxied.ID, nc: nc.ID}
}

// goldenRequest is one request of the golden test. Requests run in order: plays change the recent list and
// the unread state that later requests show. An empty path is a request the radio does not make.
type goldenRequest struct {
	name string
	xml  string // path of an XML radio (its mac is added to the query)
	json string // path of a JSON radio (its RID is in the Authorization header)
	de   bool   // German texts
}

// goldenRequests returns the requests for the IDs of one radio.
func goldenRequests(g goldenIDs) []goldenRequest {
	cat := g.category
	station := strconv.Itoa(g.station)
	podcast := strconv.Itoa(g.podcast)
	proxied := strconv.Itoa(g.proxied)
	nc := strconv.Itoa(g.nc)
	// the search of an XML radio: the station or episode by its ID, as the firmware asks for it
	search := func(kind, id string) string {
		return "/xml/Search.asp?sSearchtype=" + kind + "&Search=" + id
	}
	return []goldenRequest{
		{name: "root-de", xml: "/xml", json: "/", de: true},
		{name: "root-en", xml: "/xml", json: "/"},
		{name: "start", json: "/frontiersmart"},
		{name: "start-de", json: "/frontiersmart", de: true},
		{name: "list-stations", xml: "/xml/stations", json: "/frontiersmart/stations"},
		{name: "list-podcasts-de", xml: "/xml/podcasts", json: "/frontiersmart/podcasts", de: true},
		{name: "category-stations", xml: "/xml/category/" + strconv.Itoa(cat) + "?type=station", json: "/frontiersmart/category/" + strconv.Itoa(cat) + "?type=station"},
		{name: "category-podcasts", xml: "/xml/category/" + strconv.Itoa(cat) + "?type=podcast", json: "/frontiersmart/category/" + strconv.Itoa(cat) + "?type=podcast"},
		{name: "category-favorites", xml: "/xml/category/" + strconv.Itoa(cat), json: "/frontiersmart/category/" + strconv.Itoa(cat)},
		{name: "category-unknown", xml: "/xml/category/999999?type=station", json: "/frontiersmart/category/999999?type=station"},
		{name: "category-bad-type", xml: "/xml/category/" + strconv.Itoa(cat) + "?type=bogus", json: "/frontiersmart/category/" + strconv.Itoa(cat) + "?type=bogus"},
		{name: "podcast-episodes", xml: "/xml/podcast/" + podcast, json: "/frontiersmart/podcast/" + podcast},
		{name: "podcast-proxied", xml: "/xml/podcast/" + proxied, json: "/frontiersmart/podcast/" + proxied},
		{name: "podcast-unknown", xml: "/xml/podcast/999999", json: "/frontiersmart/podcast/999999"},
		{name: "station-info", xml: search("3", station), json: "/frontiersmart/radio/" + station},
		{name: "station-play", json: "/frontiersmart/radio/" + station + "/play"},
		{name: "episode-info", xml: search("5", podcast+"X2"), json: "/frontiersmart/episode/" + podcast + "X2"},
		{name: "episode-play", json: "/frontiersmart/episode/" + podcast + "X1/play"},
		{name: "podcast-after-play", xml: "/xml/podcast/" + podcast, json: "/frontiersmart/podcast/" + podcast},
		{name: "search-missing-station", xml: search("3", "999999"), json: "/frontiersmart/radio/999999"},
		{name: "search-error", xml: search("3", "zzz"), json: "/frontiersmart/radio/zzz"},
		{name: "search-empty", xml: search("3", "0")},
		{name: "search-wrong-type", xml: search("4", station)},
		{name: "nc-station", xml: search("3", nc), json: "/frontiersmart/radio/" + nc},
		{name: "nc-station-play", json: "/frontiersmart/radio/" + nc + "/play"},
		{name: "browse-overview", xml: "/xml/radio-browser", json: "/frontiersmart/radio-browser"},
		{name: "browse-menu-countries-de", xml: "/xml/radio-browser/countries", json: "/frontiersmart/radio-browser/countries", de: true},
		{name: "browse-states", xml: "/xml/radio-browser/countries/Germany", json: "/frontiersmart/radio-browser/countries/Germany"},
		{name: "browse-tags", xml: "/xml/radio-browser/tags/jazz", json: "/frontiersmart/radio-browser/tags/jazz"},
		{name: "browse-tags-page2", xml: "/xml/radio-browser/tags/jazz?offset=50", json: "/frontiersmart/radio-browser/tags/jazz?offset=50"},
		{name: "browse-topclick", xml: "/xml/radio-browser/topclick", json: "/frontiersmart/radio-browser/topclick"},
		{name: "browse-country-all", xml: "/xml/radio-browser/country-all/Germany", json: "/frontiersmart/radio-browser/country-all/Germany"},
		{name: "browse-invalid", xml: "/xml/radio-browser/bogus/x", json: "/frontiersmart/radio-browser/bogus/x"},
		{name: "browse-term-escaped", xml: "/xml/radio-browser/tags/a%2Fb", json: "/frontiersmart/radio-browser/tags/a%2Fb"},
		{name: "browse-play-by-id", xml: search("3", jazzStation), json: "/frontiersmart/radio/" + jazzStation + "/play"},
		{name: "browse-station-info", json: "/frontiersmart/radio/" + jazzStation},
		{name: "recent", xml: "/xml/recent", json: "/frontiersmart/recent"},
		{name: "recent-de", xml: "/xml/recent", json: "/frontiersmart/recent", de: true},
		{name: "own-streams", xml: "/xml/own-streams", json: "/frontiersmart/own-streams"},
		{name: "category-empty-id", xml: "/xml/category/", json: "/frontiersmart/category/"},
		{name: "browse-countries-page2", xml: "/xml/radio-browser/countries?offset=50", json: "/frontiersmart/radio-browser/countries?offset=50"},
		{name: "browse-states-page2", xml: "/xml/radio-browser/countries/Germany?offset=50", json: "/frontiersmart/radio-browser/countries/Germany?offset=50"},
		{name: "browse-country-all-page2", xml: "/xml/radio-browser/country-all/Germany?offset=50", json: "/frontiersmart/radio-browser/country-all/Germany?offset=50"},
		{name: "browse-bad-offset", xml: "/xml/radio-browser/tags/jazz?offset=abc", json: "/frontiersmart/radio-browser/tags/jazz?offset=abc"},
		{name: "browse-upstream-tags", xml: "/xml/radio-browser/tags/broken", json: "/frontiersmart/radio-browser/tags/broken"},
		{name: "browse-upstream-states", xml: "/xml/radio-browser/countries/Broken", json: "/frontiersmart/radio-browser/countries/Broken"},
		{name: "browse-upstream-country-all", xml: "/xml/radio-browser/country-all/Broken", json: "/frontiersmart/radio-browser/country-all/Broken"},
		{name: "episode-play-proxied", json: "/frontiersmart/episode/" + proxied + "X2/play"},
		{name: "episode-unknown", xml: search("5", podcast+"X9"), json: "/frontiersmart/episode/" + podcast + "X9"},
		{name: "episode-number-zero", xml: search("5", podcast+"X0"), json: "/frontiersmart/episode/" + podcast + "X0"},
		{name: "episode-zero-padded", xml: search("5", "0"+podcast+"X1"), json: "/frontiersmart/episode/0" + podcast + "X1"},
		{name: "unknown-path", xml: "/xml/nothing-here", json: "/frontiersmart/nothing-here"},
		{name: "old-root-search", xml: "/?sSearchtype=3&Search=" + station, json: "/?sSearchtype=3&Search=" + station},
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
			path := req.json
			if r.header == nil {
				path = req.xml
			}
			if path == "" {
				continue
			}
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
			// the JSON start page names the code in lower case in an ID ("guicode" and the code)
			body = strings.ReplaceAll(body, strings.ToLower(r.rd.Code), "gui-code")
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
