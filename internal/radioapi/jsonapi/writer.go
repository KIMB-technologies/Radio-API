package jsonapi

import (
	"fmt"
	"strconv"
	"strings"

	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/service"
)

// object is a JSON object that keeps the order of its keys, as PHP arrays do.
// Setting an existing key replaces its value in place.
type object []member

type member struct {
	key string
	val any
}

// number is a JSON number, written as it is. Numeric IDs are numbers in the
// legacy answer; hex station IDs stay strings.
type number string

// set replaces the value of key, or appends the key.
func (o *object) set(key string, val any) {
	for i := range *o {
		if (*o)[i].key == key {
			(*o)[i].val = val
			return
		}
	}
	*o = append(*o, member{key, val})
}

// get returns the value of key, or nil.
func (o object) get(key string) any {
	for _, m := range o {
		if m.key == key {
			return m.val
		}
	}
	return nil
}

// merge sets every key of src on o, as PHP array_merge does for string keys.
func (o *object) merge(src object) {
	for _, m := range src {
		o.set(m.key, m.val)
	}
}

// addEntry appends v to content.entries, creating both on first use.
func (o *object) addEntry(v object) {
	content, _ := o.get("content").(object)
	entries, _ := content.get("entries").([]any)
	content.set("entries", append(entries, v))
	o.set("content", content)
}

// part is one item of the answer: where it goes, and its type and id for the
// id chain of the page.
type part struct {
	typ       string
	id        any  // nil for none, as the legacy writer's null
	inEntries bool // true: added to content.entries; false: merged into the root
	value     object
}

// Write returns the JSON document of a page, as the legacy OutputJSON wrote it:
// PHP json_encode with JSON_PRETTY_PRINT and JSON_UNESCAPED_SLASHES.
// Items merged into the root overwrite its title and url, as in the PHP app.
func Write(p radioapi.Page) string {
	t := p.Text
	root := object{}
	root.set("id", []any{})
	root.set("title", t.Clean(p.Title, true))
	root.set("url", t.CleanURL(p.Self, true))

	typ := "directory"
	var id any
	for _, e := range p.Entries {
		it := entryPart(t, e)
		if it.inEntries {
			root.addEntry(it.value)
		} else {
			root.merge(it.value)
		}
		typ, id = it.typ, it.id
	}

	if typ == "index" {
		root.set("id", []any{"airable", "directory", "index"})
	} else {
		if id == nil {
			id = clearID(p.Title)
		}
		root.set("id", []any{"frontiersmart", typ, id})
	}

	var b strings.Builder
	encode(&b, root, 0)
	return b.String()
}

// entryPart returns the JSON form of an entry.
func entryPart(t radioapi.Text, e radioapi.Entry) part {
	switch e.Kind {
	case radioapi.KindStation:
		return stationPart(t, e)
	case radioapi.KindPodcast:
		return part{typ: "directory", inEntries: true, value: object{
			{"id", []any{"frontiersmart", "directory", idValue(e.ID)}},
			{"title", t.Clean(e.Name, true)},
			{"url", t.CleanURL(e.URL, true)},
		}}
	case radioapi.KindEpisode:
		return episodePart(t, e)
	}
	if e.Service != "" {
		// the airable index: the title is the service name, not translated
		return part{typ: "index", inEntries: true, value: object{
			{"id", []any{"frontiersmart", "service", e.Service}},
			{"title", e.Name},
			{"url", t.CleanURL(e.URL, true)},
		}}
	}
	return part{typ: "directory", inEntries: true, value: object{
		{"id", []any{"frontiersmart", "directory", clearID(e.Name)}},
		{"title", t.Clean(e.Name, true)},
		{"url", t.CleanURL(e.URL, true)},
	}}
}

// stationPart returns a station: listed as a directory (Info), or as a radio
// (Full) or a redirect to the stream (Play).
func stationPart(t radioapi.Text, e radioapi.Entry) part {
	query := "?sSearchtype=3&Search=" + e.ID
	idChain := []any{"frontiersmart", "radio", query}
	title := t.Clean(e.Name, true)
	link := t.CleanURL(t.URL(query), true)
	cover := images(t, e.Logo)

	if e.Status == radioapi.StatusInfo {
		return part{typ: "directory", inEntries: true, value: object{
			{"id", idChain},
			{"title", title},
			{"url", link},
			{"images", cover},
		}}
	}
	content := object{
		{"title", title},
		{"url", link},
		{"description", t.Clean(e.Desc, false)},
		{"images", cover},
		{"streams", streams(t, query+"&play")},
	}
	if e.Status == radioapi.StatusPlay {
		return part{typ: "redirect", id: idValue(e.ID), value: object{
			{"url", t.CleanURL(e.URL, false)},
			{"codec", codec()},
			{"content", content},
		}}
	}
	return part{typ: "radio", id: idValue(e.ID), value: content}
}

// episodePart returns an episode: listed as a feed item (Info), or as the
// episode (Full) or a redirect to the audio (Play).
func episodePart(t radioapi.Text, e radioapi.Entry) part {
	fullID := fmt.Sprintf("%sX%d", e.PodcastID, e.EpisodeID)
	query := "?sSearchtype=5&Search=" + fullID
	content := object{
		{"title", t.Clean(e.Title, true)},
		{"url", t.CleanURL(t.URL(query), true)},
		{"description", t.Clean(e.Desc, false)},
		{"images", images(t, e.Logo)},
		{"streams", streams(t, query+"&play")},
	}
	if e.Status == radioapi.StatusInfo {
		value := append(object{{"id", []any{"frontiersmart", "episode", query}}}, content...)
		return part{typ: "feed", id: idValue(e.PodcastID), inEntries: true, value: value}
	}
	if e.Status == radioapi.StatusPlay {
		return part{typ: "redirect", id: fullID, value: object{
			{"url", t.CleanURL(e.URL, false)},
			{"codec", codec()},
			{"content", content},
		}}
	}
	return part{typ: "episode", id: fullID, value: content}
}

// images is the cover of an item; a missing logo gives the default image.
func images(t radioapi.Text, logo service.Image) []any {
	return []any{object{
		{"url", t.CleanURL(t.Image(logo), true)},
		{"size", []any{150, 150}},
		{"type", "cover"},
	}}
}

// streams is the one MP3 stream at the given query of the radio.
func streams(t radioapi.Text, query string) []any {
	return []any{object{
		{"url", t.CleanURL(t.URL(query), true)},
		{"codec", codec()},
		{"reliability", 1},
	}}
}

// codec is the MP3 codec of all streams.
func codec() object {
	return object{{"name", "MP3"}, {"bitrate", 64}}
}

// idValue returns numeric IDs as JSON numbers and other IDs as strings.
func idValue(id string) any {
	if _, err := strconv.ParseUint(id, 10, 64); err == nil {
		return number(id)
	}
	return id
}

// clearID lowercases ASCII and keeps only a-z and 0-9, as the legacy clearId.
func clearID(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// encode writes v as PHP's json_encode with JSON_PRETTY_PRINT would: four
// spaces per level, empty arrays as [] and non-ASCII as lowercase \u escapes.
func encode(b *strings.Builder, v any, depth int) {
	switch v := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case int:
		b.WriteString(strconv.Itoa(v))
	case number:
		b.WriteString(string(v))
	case string:
		quote(b, v)
	case object:
		if len(v) == 0 {
			b.WriteString("[]") // an empty PHP array is a list
			return
		}
		b.WriteString("{\n")
		for i, m := range v {
			if i > 0 {
				b.WriteString(",\n")
			}
			b.WriteString(strings.Repeat("    ", depth+1))
			quote(b, m.key)
			b.WriteString(": ")
			encode(b, m.val, depth+1)
		}
		b.WriteString("\n" + strings.Repeat("    ", depth) + "}")
	case []any:
		if len(v) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, e := range v {
			if i > 0 {
				b.WriteString(",\n")
			}
			b.WriteString(strings.Repeat("    ", depth+1))
			encode(b, e, depth+1)
		}
		b.WriteString("\n" + strings.Repeat("    ", depth) + "]")
	default:
		quote(b, fmt.Sprint(v))
	}
}

// quote writes a JSON string as PHP does: \" \\ \b \f \n \r \t, other control
// characters and all characters above U+007F as lowercase \u escapes (with
// surrogate pairs above U+FFFF). The slash and U+007F are written as they are.
func quote(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			switch {
			case r < 0x20:
				fmt.Fprintf(b, `\u%04x`, r)
			case r < 0x80:
				b.WriteRune(r)
			case r <= 0xFFFF:
				fmt.Fprintf(b, `\u%04x`, r)
			default:
				r -= 0x10000
				fmt.Fprintf(b, `\u%04x\u%04x`, 0xD800|r>>10, 0xDC00|r&0x3FF)
			}
		}
	}
	b.WriteByte('"')
}
