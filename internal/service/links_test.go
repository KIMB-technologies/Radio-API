package service

import (
	"testing"

	"kimb-technologies.eu/radio-api/internal/store"
)

// A proxied station links to a stream of its radio, without identity: the adapters add that.
func TestStationLinkIsAStreamOfTheRadio(t *testing.T) {
	rd := store.Radio{ID: 7}
	got := stationLink(rd, store.Item{ID: 1001, URL: "https://example.com/a", Proxy: true})
	if got != (Link{RadioID: 7, StreamID: "1001"}) {
		t.Errorf("proxied station: link = %+v, want the stream 1001 of radio 7", got)
	}
	got = stationLink(rd, store.Item{ID: 1002, URL: "https://example.com/b"})
	if got != (Link{URL: "https://example.com/b"}) {
		t.Errorf("station not proxied: link = %+v, want its URL", got)
	}
}

func TestParseStreamID(t *testing.T) {
	uuid := "0123456789abcdef0123456789abcdef"
	for _, c := range []struct {
		text string
		want StreamID
	}{
		{"1000", StreamID{Kind: StreamStation, ID: 1000}},
		{"0001001", StreamID{Kind: StreamStation, ID: 1001}}, // leading zeros, as the legacy app took them
		{"999", StreamID{Kind: StreamOwn, ID: 999}},
		{"0005", StreamID{Kind: StreamOwn, ID: 5}},
		{"1", StreamID{Kind: StreamOwn, ID: 1}},
		{"1001X2", StreamID{Kind: StreamEpisode, ID: 1001, Episode: 2}},
		{"0001001X02", StreamID{Kind: StreamEpisode, ID: 1001, Episode: 2}},
		{uuid, StreamID{Kind: StreamBrowser, UUID: uuid}},
		// a Radio-Browser ID in upper case is read in lower case
		{"0123456789ABCDEF0123456789ABCDEF", StreamID{Kind: StreamBrowser, UUID: "0123456789abcdef0123456789abcdef"}},
	} {
		got, err := ParseStreamID(c.text)
		if err != nil || got != c.want {
			t.Errorf("ParseStreamID(%q) = %+v, %v; want %+v", c.text, got, err, c.want)
		}
	}
	for _, text := range []string{"", "abc", "1001X", "X1", "1001X2X3", "1001x2", "0123456789ABCDEF0123456789ABCDEG", "-1"} {
		if _, err := ParseStreamID(text); err == nil {
			t.Errorf("ParseStreamID(%q): no error, want ErrInvalid", text)
		}
	}
	// String is the form in a path: the same ID again, for the forms without leading zeros
	for _, text := range []string{"1000", "1001X2", "5", uuid} {
		id, _ := ParseStreamID(text)
		if id.String() != text {
			t.Errorf("String of %q = %q", text, id.String())
		}
	}
}

func TestValidIdentity(t *testing.T) {
	if !ValidMAC("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa") || ValidMAC("xyz") || ValidMAC("") {
		t.Error("ValidMAC: wrong answer")
	}
	if !ValidRID("NAJJG59PI2T0K1L7L5Y8") || ValidRID("najjg59pi2") || ValidRID("") {
		t.Error("ValidRID: wrong answer")
	}
}
