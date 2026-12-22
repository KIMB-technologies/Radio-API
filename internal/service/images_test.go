package service

import (
	"errors"
	"testing"

	"kimb-technologies.eu/radio-api/internal/media/images"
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
