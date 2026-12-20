package emulator

import (
	"bytes"
	"encoding/json"
	"errors"
)

// jsonAnswer is an answer of the JSON radio protocol, read leniently: the fields the radio uses, and
// nothing else. Numbers are read as their digits (json.Number), so an ID of 1000000 is not printed as 1e+06.
type jsonAnswer struct {
	ID          []string
	Title       string
	URL         string
	Description string
	Entries     []jsonEntry // content.entries: the items of a list
	Streams     []jsonLink  // the play links of a station or an episode
	Images      []jsonLink  // the covers (only the URL is used)
	Codec       string      // the codec name of the answer, or of its first stream
}

// jsonEntry is one item of a list: its id chain, title and URL.
type jsonEntry struct {
	ID    []string
	Title string
	URL   string
}

// jsonLink is a stream or an image: its URL, and the codec name of a stream.
type jsonLink struct {
	URL   string
	Codec string
}

// Type is the second part of the id chain: directory, service, radio, feed, episode or redirect. It is ""
// when the id is missing.
func (a jsonAnswer) Type() string {
	if len(a.ID) > 1 {
		return a.ID[1]
	}
	return ""
}

// ParseJSON reads an answer of the JSON radio. The error is for text that is not a JSON object.
func ParseJSON(body []byte) (jsonAnswer, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return jsonAnswer{}, err
	}
	if root == nil {
		return jsonAnswer{}, errors.New("the answer is not a JSON object")
	}
	content, _ := root["content"].(map[string]any)
	// a redirect or a single item has its fields at the top level, a list has them in content
	pick := func(key string) any {
		if v, ok := root[key]; ok && v != nil {
			return v
		}
		if content != nil {
			return content[key]
		}
		return nil
	}

	a := jsonAnswer{
		ID:          jsonStrings(root["id"]),
		Title:       jsonString(root["title"]),
		URL:         jsonString(root["url"]),
		Description: jsonString(pick("description")),
		Streams:     jsonLinks(pick("streams")),
		Images:      jsonLinks(pick("images")),
		Codec:       jsonCodec(root["codec"]),
	}
	if content != nil {
		a.Entries = jsonEntries(content["entries"])
	}
	if a.Codec == "" && len(a.Streams) > 0 {
		a.Codec = a.Streams[0].Codec
	}
	return a, nil
}

// jsonString returns the text of a string or number value, "" for anything else.
func jsonString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return ""
}

// jsonStrings returns the text of each value of a list (the id chains).
func jsonStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, jsonString(x))
	}
	return out
}

// jsonLinks reads a list of stream or image objects.
func jsonLinks(v any) []jsonLink {
	list, _ := v.([]any)
	var out []jsonLink
	for _, x := range list {
		m, _ := x.(map[string]any)
		out = append(out, jsonLink{URL: jsonString(m["url"]), Codec: jsonCodec(m["codec"])})
	}
	return out
}

// jsonEntries reads the entries of a list.
func jsonEntries(v any) []jsonEntry {
	list, _ := v.([]any)
	var out []jsonEntry
	for _, x := range list {
		m, _ := x.(map[string]any)
		out = append(out, jsonEntry{ID: jsonStrings(m["id"]), Title: jsonString(m["title"]), URL: jsonString(m["url"])})
	}
	return out
}

// jsonCodec returns the name of a codec object ("MP3"), "" if there is none.
func jsonCodec(v any) string {
	m, _ := v.(map[string]any)
	return jsonString(m["name"])
}
