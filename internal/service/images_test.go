package service

import (
	"errors"
	"strconv"
	"testing"

	"kimb-technologies.eu/radio-api/internal/media/images"
	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/store"
)

func TestParseImageID(t *testing.T) {
	ok := map[string]StreamKind{
		"1000":                             StreamStation,
		"0123":                             StreamOwn, // an own stream, below 1000
		"0123456789abcdef0123456789abcdef": StreamBrowser,
	}
	for text, kind := range ok {
		id, err := ParseImageID(text)
		if err != nil || id.Kind != kind {
			t.Errorf("ParseImageID(%q) = %+v, %v; want kind %d", text, id, err, kind)
		}
	}
	// an episode has the logo of its podcast: its own ID is not an image ID
	for _, text := range []string{"1001X2", "", "abc", "0123456789abcdef0123456789abcdeg"} {
		if _, err := ParseImageID(text); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseImageID(%q) = %v, want ErrInvalid", text, err)
		}
	}
}

// The link decision with the image cache off (the service has no cache): an entry with an outside logo
// links to the logo, an entry without one to the image route (which answers the default image). The minimal
// build has no image route at all.
func TestLogoLinks(t *testing.T) {
	s := New(Options{})
	outside := s.logo(7, "1000", "https://example.com/a.png")
	if outside.URL != "https://example.com/a.png" || outside.ImageID != "" {
		t.Errorf("outside logo = %+v", outside)
	}
	if got := s.logo(7, "1000", "not a link"); got.URL != "" {
		t.Errorf("logo that is not http = %+v, want none", got)
	}
	empty := s.logo(7, "1000", "")
	if images.Available {
		if empty.RadioID != 7 || empty.ImageID != "1000" || empty.URL != "" {
			t.Errorf("entry without logo = %+v, want the image route", empty)
		}
	} else if empty != (Image{}) {
		t.Errorf("minimal build: entry without logo = %+v, want none", empty)
	}
}

// TestPodcastLogo: the logo of the feed comes first, the one the user entered is used if the feed has none.
func TestPodcastLogo(t *testing.T) {
	const feed, own = "https://feed.test/a.png", "https://own.test/b.png"
	for _, c := range [][3]string{{feed, own, feed}, {"", own, own}, {"/a.png", own, own}, {feed, "", feed}, {"", "", ""}} {
		p := Podcast{Item: store.Item{Logo: c[1]}, Feed: podcast.Feed{Logo: c[0]}}
		if got := p.Logo(); got != c[2] {
			t.Errorf("feed %q, own %q: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// TestEpisodeShowsOwnLogo: a radio gets the logo the user entered with an episode of a feed without a logo.
func TestEpisodeShowsOwnLogo(t *testing.T) {
	f := newFixture(t)
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	const own = "https://own.test/b.png"
	it, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{Kind: store.KindPodcast, Type: "rss", Name: "Show", URL: f.feedURL(), Logo: own})
	if err != nil {
		t.Fatal(err)
	}
	pod, err := f.svc.podcast(f.ctx, rd.ID, it.ID)
	if err != nil || pod.Feed.Logo != "" {
		t.Fatalf("logo of the feed %q, %v; want none", pod.Feed.Logo, err)
	}
	d, err := f.svc.Episode(f.ctx, rd, it.ID, 1)
	if err != nil || d.Entry.Logo.URL != own {
		t.Errorf("logo %+v, %v; want %s", d.Entry.Logo, err, own)
	}
	if !images.Available {
		return
	}
	if img, err := f.svc.ImageOf(f.ctx, rd.ID, strconv.Itoa(it.ID)); err != nil || img.URL != own {
		t.Errorf("image route: %q, %v; want %s", img.URL, err, own)
	}
}
