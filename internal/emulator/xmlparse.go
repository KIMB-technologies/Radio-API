package emulator

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Field is one element of an XML item, with its text, in the order it came.
type Field struct {
	Name  string
	Value string
}

// Item is one <Item> of an XML answer. The radio reads the fields of an item by their names.
type Item struct {
	Type   string // the ItemType, e.g. Dir, Station, ShowEpisode, Previous
	Fields []Field
}

// Get returns the value of the field name and whether it is there (an empty value counts as there).
func (it Item) Get(name string) (string, bool) {
	for _, f := range it.Fields {
		if f.Name == name {
			return f.Value, true
		}
	}
	return "", false
}

// Has reports whether the field name is there.
func (it Item) Has(name string) bool {
	_, ok := it.Get(name)
	return ok
}

// Title is the name to show for the item, whatever field its type keeps it in.
func (it Item) Title() string {
	for _, name := range []string{"Title", "StationName", "ShowOnDemandName", "ShowEpisodeName", "ShowName", "UrlPrevious"} {
		if v, ok := it.Get(name); ok && v != "" {
			if name == "UrlPrevious" {
				return "Previous"
			}
			return v
		}
	}
	return "(" + it.Type + ")"
}

// Listing is a parsed XML answer: the ItemCount and the items in the order the answer has them.
type Listing struct {
	Count string // the text of ItemCount, as sent
	Items []Item
}

// ErrNoListing is returned for an answer without a ListOfItems element.
var ErrNoListing = errors.New("no ListOfItems element in the answer")

// ParseListing reads an XML answer of the radio protocol. The parser is lenient, as the radios are: the
// server writes a bare "&" in URLs, and the radio itself reads "&amp;" and "&" alike.
func ParseListing(body []byte) (Listing, error) {
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Strict = false

	var (
		l       Listing
		inRoot  bool
		item    *Item
		field   string
		text    strings.Builder
		depth   int // depth below ListOfItems
		inField bool
	)
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return l, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if !inRoot {
				if name == "ListOfItems" {
					inRoot = true
				}
				continue
			}
			depth++
			switch {
			case depth == 1 && name == "Item":
				item = &Item{}
			case depth == 1 && name == "ItemCount":
				field = "ItemCount"
				inField = true
				text.Reset()
			case depth == 2 && item != nil:
				field = name
				inField = true
				text.Reset()
			}
		case xml.CharData:
			if inField {
				text.Write(t)
			}
		case xml.EndElement:
			if !inRoot {
				continue
			}
			if t.Name.Local == "ListOfItems" && depth == 0 {
				return l, nil
			}
			depth--
			switch {
			case depth == 0 && t.Name.Local == "ItemCount":
				l.Count = strings.TrimSpace(text.String())
				inField = false
			case depth == 1 && item != nil && t.Name.Local == field:
				v := strings.TrimSpace(text.String())
				if field == "ItemType" {
					item.Type = v
				} else {
					item.Fields = append(item.Fields, Field{Name: field, Value: v})
				}
				inField = false
			case depth == 0 && t.Name.Local == "Item" && item != nil:
				if item.Type == "" {
					item.Type = "(no ItemType)"
				}
				l.Items = append(l.Items, *item)
				item = nil
			}
		}
	}
	if !inRoot {
		return l, ErrNoListing
	}
	return l, nil
}
