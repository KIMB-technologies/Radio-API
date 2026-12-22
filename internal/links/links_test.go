package links

import (
	"net/url"
	"testing"

	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

func testTree() Tree {
	return Tree{
		Prefix:  "/p",
		Escape:  url.PathEscape,
		Station: func(id string) string { return "/s/" + id },
		Episode: func(id string) string { return "/e/" + id },
	}
}

func TestTreePath(t *testing.T) {
	tree := testTree()
	for _, c := range []struct {
		place service.Place
		want  string
	}{
		{service.Place{Kind: service.PlaceNone}, ""},
		{service.Place{Kind: service.PlaceRoot}, "/p"},
		{service.Place{Kind: service.PlaceGUI}, "/p"},
		{service.Place{Kind: service.PlaceSection, Type: store.KindStation}, "/p/stations"},
		{service.Place{Kind: service.PlaceSection, Type: store.KindPodcast}, "/p/podcasts"},
		{service.Place{Kind: service.PlaceCategory, ID: 7}, "/p/category/7"},
		{service.Place{Kind: service.PlaceCategory, ID: 7, Type: store.KindPodcast}, "/p/category/7?type=podcast"},
		{service.Place{Kind: service.PlacePodcast, ID: 1001}, "/p/podcast/1001"},
		{service.Place{Kind: service.PlaceStation, ID: 1002}, "/s/1002"},
		{service.Place{Kind: service.PlaceStation, UUID: "0123456789ABCDEF0123456789abcdef"}, "/s/0123456789abcdef0123456789abcdef"},
		{service.Place{Kind: service.PlaceEpisode, ID: 1001, Episode: 3}, "/e/1001X3"},
		{service.Place{Kind: service.PlaceRecent}, "/p/recent"},
		{service.Place{Kind: service.PlaceOwnStreams}, "/p/own-streams"},
		{service.Place{Kind: service.PlaceBrowse}, "/p/radio-browser"},
		{service.Place{Kind: service.PlaceBrowse, By: "tags", Term: "rock & roll", Offset: 50}, "/p/radio-browser/tags/rock%20&%20roll?offset=50"},
	} {
		if got := tree.Path(c.place); got != c.want {
			t.Errorf("Path(%+v) = %q, want %q", c.place, got, c.want)
		}
	}
}

func TestIDs(t *testing.T) {
	if got := EpisodeID(service.Place{ID: 5}); got != "5" {
		t.Errorf("own stream as episode: %q, want 5", got)
	}
	if got := StationID(service.Place{ID: 1001}); got != "1001" {
		t.Errorf("station: %q, want 1001", got)
	}
}

func TestStreamAndImage(t *testing.T) {
	if got := Stream(service.Link{URL: "http://x/a.mp3"}); got != "" {
		t.Errorf("outside stream: %q, want empty", got)
	}
	if got := Stream(service.Link{RadioID: 2, StreamID: "1001"}); got != "/api/radios/2/utils/stream/1001" {
		t.Errorf("stream: %q", got)
	}
	if got := Stream(service.Link{RadioID: 2, StreamID: "1001", Nextcloud: true}); got != "/api/radios/2/utils/nextcloud/1001" {
		t.Errorf("nextcloud: %q", got)
	}
	if got := Image(service.Image{URL: "http://x/a.png"}); got != "" {
		t.Errorf("outside image: %q, want empty", got)
	}
	if got := Image(service.Image{RadioID: 2, ImageID: "1001"}); got != "/api/radios/2/utils/image/1001" {
		t.Errorf("image: %q", got)
	}
}
