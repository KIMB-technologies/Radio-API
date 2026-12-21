package jsonapi

import (
	"encoding/json"
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/radioapi"
)

// testText is the English text with the base URL of a radio at radio.example.
func testText() radioapi.Text {
	return radioapi.NewText(nil, "en", "http://radio.example/", false)
}

func TestEncodePrettyLayout(t *testing.T) {
	v := object{
		{"a", "x"},
		{"b", []any{}},
		{"c", object{{"d", number("3")}}},
		{"e", object{}},
	}
	var b strings.Builder
	encode(&b, v, 0)
	want := "{\n" +
		"    \"a\": \"x\",\n" +
		"    \"b\": [],\n" +
		"    \"c\": {\n" +
		"        \"d\": 3\n" +
		"    },\n" +
		"    \"e\": []\n" +
		"}"
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestQuoteEscapesLikePHP(t *testing.T) {
	cases := map[string]string{
		"plain/slash":   `"plain/slash"`,
		"q\"b\\n\n\t\r": `"q\"b\\n\n\t\r"`,
		"é":             `"\u00e9"`,
		"\x01\b\f":      `"\u0001\b\f"`,
		"😀":             `"\ud83d\ude00"`,
		"\x7f":          "\"\x7f\"",
	}
	for in, want := range cases {
		var b strings.Builder
		quote(&b, in)
		if b.String() != want {
			t.Errorf("quote(%q) = %s, want %s", in, b.String(), want)
		}
	}
}

func TestClearIDKeepsLowercaseAlphanumerics(t *testing.T) {
	if got := clearID("Radio Stations 2!"); got != "radiostations2" {
		t.Fatalf("clearID = %q", got)
	}
}

func TestIDValueNumericIsNumber(t *testing.T) {
	if v, ok := idValue("1001").(number); !ok || v != "1001" {
		t.Fatalf("idValue(1001) = %#v, want number", idValue("1001"))
	}
	if v, ok := idValue("0123abc").(string); !ok || v != "0123abc" {
		t.Fatalf("idValue(hex) = %#v, want string", idValue("0123abc"))
	}
}

func TestWriteIndexUsesAirableChain(t *testing.T) {
	p := radioapi.Page{
		Text:  testText(),
		Index: true,
		Self:  "",
		Title: "Start",
		Entries: []radioapi.Entry{
			{Service: "radio", Name: "Radio", URL: "index"},
			{Service: "feed", Name: "Podcast", URL: "index"},
		},
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(Write(p)), &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	id := doc["id"].([]any)
	if id[0] != "airable" || id[1] != "directory" || id[2] != "index" {
		t.Fatalf("id = %v, want airable chain", id)
	}
	entries := doc["content"].(map[string]any)["entries"].([]any)
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
}

func TestWriteStationFullMergesIntoRoot(t *testing.T) {
	p := radioapi.Page{
		Text:  testText(),
		Self:  "/list?tid=1",
		Title: "Stations",
		Entries: []radioapi.Entry{
			{Kind: radioapi.KindStation, Status: radioapi.StatusFull, ID: "1001", Name: "Test FM", URL: "http://stream.test/a.mp3",
				Page: "http://radio.example/frontiersmart/radio/1001", Play: "http://radio.example/frontiersmart/radio/1001/play"},
		},
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(Write(p)), &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if doc["title"] != "Test FM" {
		t.Fatalf("title = %v, want station title merged into root", doc["title"])
	}
	id := doc["id"].([]any)
	if id[0] != "frontiersmart" || id[1] != "radio" || id[2] != 1001.0 {
		t.Fatalf("id = %v, want frontiersmart/radio/1001", id)
	}
	if _, ok := doc["streams"]; !ok {
		t.Fatalf("missing streams in root: %v", doc)
	}
	streams := doc["streams"].([]any)
	if url := streams[0].(map[string]any)["url"]; url != "http://radio.example/frontiersmart/radio/1001/play" {
		t.Fatalf("play link = %v, want the play path of the station", url)
	}
}

func TestWriteStationInfoIsDirectoryEntry(t *testing.T) {
	p := radioapi.Page{
		Text:  testText(),
		Title: "Stations",
		Entries: []radioapi.Entry{
			{Kind: radioapi.KindStation, Status: radioapi.StatusInfo, ID: "1001", Name: "Test FM",
				Page: "http://radio.example/frontiersmart/radio/1001"},
		},
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(Write(p)), &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	entry := doc["content"].(map[string]any)["entries"].([]any)[0].(map[string]any)
	id := entry["id"].([]any)
	// the id is the path of the station: the radio joins the id to its path, and the url is that path too
	if id[0] != "frontiersmart" || id[1] != "radio" || id[2] != 1001.0 {
		t.Fatalf("entry id = %v, want frontiersmart/radio/1001", id)
	}
	if url := entry["url"]; url != "http://radio.example/frontiersmart/radio/1001" {
		t.Fatalf("entry url = %v, want the path of its id", url)
	}
	if _, ok := entry["streams"]; ok {
		t.Fatal("Info station must not have streams")
	}
}

// An own stream that is not live is an episode without a number: its ID is the stream ID alone.
func TestWriteEpisodeWithoutNumberIsItsStreamID(t *testing.T) {
	for _, status := range []radioapi.Status{radioapi.StatusInfo, radioapi.StatusFull, radioapi.StatusPlay} {
		p := radioapi.Page{
			Text: testText(),
			Entries: []radioapi.Entry{
				{Kind: radioapi.KindEpisode, Status: status, PodcastID: "5", EpisodeID: 0, Name: "File", Title: "File",
					Page: "http://radio.example/frontiersmart/episode/5"},
			},
		}
		out := Write(p)
		if !strings.Contains(out, "/frontiersmart/episode/5") || strings.Contains(out, "X0") {
			t.Errorf("status %d: episode without a number:\n%s", status, out)
		}
	}
}
