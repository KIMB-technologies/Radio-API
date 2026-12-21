package emulator

import (
	"strings"
	"testing"
)

func TestCheckStreamType(t *testing.T) {
	tests := []struct {
		ct, mime string
		level    Level
	}{
		{"audio/mpeg", "MP3", LevelInfo},
		{"audio/aac", "AAC", LevelInfo},
		{"audio/aac", "MP3", LevelWarn},
		{"audio/ogg", "", LevelInfo},
		{"audio/x-mpegurl", "MP3", LevelInfo},
		{"text/html", "MP3", LevelError},
		{"", "MP3", LevelWarn},
		{"application/octet-stream", "MP3", LevelWarn},
		{"video/mp4", "MP3", LevelWarn},
	}
	for _, tt := range tests {
		fs := checkStreamType(tt.ct, tt.mime)
		if len(fs) != 1 || fs[0].Level != tt.level {
			t.Errorf("checkStreamType(%q, %q) = %+v, want level %v", tt.ct, tt.mime, fs, tt.level)
		}
	}
}

func TestCheckLogoType(t *testing.T) {
	tests := map[string]Level{
		"image/png":  LevelInfo,
		"image/jpeg": LevelInfo,
		"image/gif":  LevelWarn,
		"text/html":  LevelError,
		"":           LevelWarn,
	}
	for ct, want := range tests {
		fs := checkLogoType(ct)
		if len(fs) != 1 || fs[0].Level != want {
			t.Errorf("checkLogoType(%q) = %+v, want level %v", ct, fs, want)
		}
	}
}

func TestMediaType(t *testing.T) {
	if got := mediaType("Audio/MPEG; charset=binary"); got != "audio/mpeg" {
		t.Errorf("mediaType = %q", got)
	}
}

func TestCheckListingItems(t *testing.T) {
	tgt := Target{Host: XMLHost}
	ok := Exchange{Status: 200, StatusText: "200 OK", Received: headers("Content-Length", "10")}

	// a Previous item that is not first, an ItemCount that does not fit, a Dir without URL
	l := Listing{Count: "5", Items: []Item{
		{Type: "Dir", Fields: []Field{{Name: "Title", Value: "A"}, {Name: "UrlDir", Value: "http://" + XMLHost + "/a"}}},
		{Type: "Previous", Fields: []Field{{Name: "UrlPrevious", Value: "http://" + XMLHost + "/"}}},
		{Type: "Dir", Fields: []Field{{Name: "Title", Value: "B"}}},
	}}
	fs := checkListing(tgt, ok, l, nil)
	for _, want := range []string{"Previous is item 2", "ItemCount is 5", "Dir \"B\" has no UrlDir"} {
		if !containsText(findingTexts(fs), want) {
			t.Errorf("want %q in %v", want, findingTexts(fs))
		}
	}
}

func TestCheckListingForeignHost(t *testing.T) {
	tgt := Target{Host: "my-radio.com:8080"}
	ok := Exchange{Status: 200, StatusText: "200 OK", Received: headers("Content-Length", "10")}
	l := Listing{Count: "1", Items: []Item{
		{Type: "Dir", Fields: []Field{{Name: "Title", Value: "A"}, {Name: "UrlDir", Value: "http://radio.example.net/xml/stations"}}},
	}}
	fs := checkListing(tgt, ok, l, nil)
	if !containsText(findingTexts(fs), "point to radio.example.net") {
		t.Errorf("want a foreign host warning, got %v", findingTexts(fs))
	}
}

func TestForeignHostIsWarnedOncePerList(t *testing.T) {
	tgt := Target{Host: XMLHost}
	ok := Exchange{Status: 200, StatusText: "200 OK", Received: headers("Content-Length", "10")}
	var items []Item
	for i := 0; i < 6; i++ {
		items = append(items, Item{Type: "Dir", Fields: []Field{
			{Name: "Title", Value: "Podcast"}, {Name: "UrlDir", Value: "http://radio.example.net/list"}}})
	}
	fs := checkListing(tgt, ok, Listing{Count: "6", Items: items}, nil)
	var warns []string
	for _, f := range fs {
		if strings.Contains(f.Text, "radio.example.net") {
			warns = append(warns, f.Text)
		}
	}
	if len(warns) != 1 {
		t.Fatalf("want one warning for six items, got %d: %v", len(warns), warns)
	}
	if !strings.Contains(warns[0], "6 item(s)") {
		t.Errorf("want the count of items in %q", warns[0])
	}
}

func findingTexts(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Text)
	}
	return out
}

func headers(kv ...string) map[string][]string {
	h := map[string][]string{}
	for i := 0; i < len(kv); i += 2 {
		h[kv[i]] = []string{kv[i+1]}
	}
	return h
}

// A station or an episode is requested by the path of its id, and its url is that path: a url elsewhere is a
// finding, a url that is the same path is not.
func TestJSONStationURLIsItsIDPath(t *testing.T) {
	tgt := Target{Base: "https://radio.example", Host: "radio.example", Scheme: "https"}
	a := jsonAnswer{Entries: []jsonEntry{
		{ID: []string{"frontiersmart", "radio", "1000"}, Title: "Same", URL: "https://radio.example/frontiersmart/radio/1000"},
		{ID: []string{"frontiersmart", "episode", "2000X1"}, Title: "Episode", URL: "https://radio.example/frontiersmart/episode/2000X1"},
		{ID: []string{"frontiersmart", "radio", "1001"}, Title: "Elsewhere", URL: "https://radio.example/?sSearchtype=3&Search=1001"},
	}}
	fs := checkJSONEntries(tgt, a)
	if len(fs) != 1 || !containsText(findingTexts(fs), `"Elsewhere" has the url`) {
		t.Fatalf("findings = %v, want one finding for the station with another url", findingTexts(fs))
	}
}
