package xmlapi

import (
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/radioapi"
)

// testText is the English text with the base URL of a radio at radio.example.
func testText() radioapi.Text {
	return radioapi.NewText(nil, "en", "http://radio.example/", false)
}

func TestWriteCountsEntriesWithoutPrevious(t *testing.T) {
	p := radioapi.Page{
		Text: testText(),
		Entries: []radioapi.Entry{
			{Kind: radioapi.KindDir, Name: "One", URL: "/list?cat=1"},
			{Kind: radioapi.KindDir, Name: "Two", URL: "/list?cat=2"},
		},
	}
	out := Write(p)
	if !strings.Contains(out, "<ItemCount>2</ItemCount>") {
		t.Fatalf("missing ItemCount 2:\n%s", out)
	}
	if strings.Contains(out, "Previous") {
		t.Fatalf("unexpected Previous item:\n%s", out)
	}
}

func TestWritePreviousIsFirstAndNotCounted(t *testing.T) {
	p := radioapi.Page{
		Text: testText(),
		Prev: "/list?tid=1",
		Entries: []radioapi.Entry{
			{Kind: radioapi.KindDir, Name: "One", URL: "/list?cat=1"},
		},
	}
	out := Write(p)
	if !strings.Contains(out, "<ItemCount>1</ItemCount>") {
		t.Fatalf("Previous must not be counted:\n%s", out)
	}
	prev := strings.Index(out, "<ItemType>Previous</ItemType>")
	dir := strings.Index(out, "<ItemType>Dir</ItemType>")
	if prev < 0 || dir < 0 || prev > dir {
		t.Fatalf("Previous must come before the entries:\n%s", out)
	}
	if !strings.Contains(out, "<UrlPrevious>") || !strings.Contains(out, "<UrlPreviousBackUp>") {
		t.Fatalf("missing Previous URLs:\n%s", out)
	}
}

func TestWriteStationInfoHasOnlyBasicFields(t *testing.T) {
	p := radioapi.Page{
		Text: testText(),
		Entries: []radioapi.Entry{
			{Kind: radioapi.KindStation, Status: radioapi.StatusInfo, ID: "1001", Name: "Test FM"},
		},
	}
	out := Write(p)
	for _, want := range []string{
		"<ItemType>Station</ItemType>",
		"<StationId>1001</StationId>",
		"<StationName>Test FM</StationName>",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "StationUrl") || strings.Contains(out, "StationFormat") {
		t.Fatalf("Info station must not have the Full fields:\n%s", out)
	}
}

func TestWriteStationFullHasStreamFields(t *testing.T) {
	p := radioapi.Page{
		Text: testText(),
		Entries: []radioapi.Entry{
			{Kind: radioapi.KindStation, Status: radioapi.StatusFull, ID: "1001", Name: "Test FM", URL: "http://stream.test/a.mp3", Desc: "Desc"},
		},
	}
	out := Write(p)
	for _, want := range []string{
		"<StationUrl>",
		"<StationDesc>Desc</StationDesc>",
		"<StationFormat>Radio</StationFormat>",
		"<StationLocation>Earth</StationLocation>",
		"<StationBandWidth>32</StationBandWidth>",
		"<StationMime>MP3</StationMime>",
		"<Relia>5</Relia>",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestWriteEpisodeIDIsPodcastXEpisode(t *testing.T) {
	p := radioapi.Page{
		Text: testText(),
		Entries: []radioapi.Entry{
			{Kind: radioapi.KindEpisode, Status: radioapi.StatusInfo, PodcastID: "1005", EpisodeID: 2, Name: "Show", Title: "Episode 2"},
		},
	}
	out := Write(p)
	for _, want := range []string{
		"<ItemType>ShowEpisode</ItemType>",
		"<ShowEpisodeID>1005X2</ShowEpisodeID>",
		"<ShowEpisodeName>Episode 2</ShowEpisodeName>",
		"<ShowFormat>Podcast</ShowFormat>",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestWriteStartsWithXMLDeclaration(t *testing.T) {
	out := Write(radioapi.Page{Text: testText()})
	if !strings.HasPrefix(out, `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`) {
		t.Fatalf("missing declaration:\n%s", out)
	}
	if !strings.Contains(out, "<ItemCount>0</ItemCount>") {
		t.Fatalf("empty page must count 0:\n%s", out)
	}
}

// An own stream that is not live is an episode without a number: its ID is the stream ID alone.
func TestWriteEpisodeWithoutNumberIsItsStreamID(t *testing.T) {
	p := radioapi.Page{
		Text: testText(),
		Entries: []radioapi.Entry{
			{Kind: radioapi.KindEpisode, Status: radioapi.StatusInfo, PodcastID: "5", EpisodeID: 0, Name: "File", Title: "File"},
		},
	}
	out := Write(p)
	if !strings.Contains(out, "<ShowEpisodeID>5</ShowEpisodeID>") || strings.Contains(out, "5X0") {
		t.Fatalf("episode without a number:\n%s", out)
	}
}
