package radioserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/store"
)

// The radios crash on long lists, so no list has more than radioapi.MaxDisplayItems entries, however many items the
// radio has. Items above it are reached through categories, whose lists are limited on their own.
func TestLongListsAreCut(t *testing.T) {
	const perList = radioapi.MaxDisplayItems + 5
	f := newFixture(t)
	ctx := context.Background()
	rid := testRID
	jsonRadio, err := f.st.RegisterRadio(ctx, nil, &rid)
	if err != nil {
		t.Fatal(err)
	}

	// xmlCount returns the entries the XML list says it has, after checking them against the ones it has
	xmlCount := func(path string) int {
		t.Helper()
		rec := f.do(path+"?mac="+testMAC, nil)
		var n int
		_, after, _ := strings.Cut(rec.Body.String(), "<ItemCount>")
		if _, err := fmt.Sscanf(after, "%d<", &n); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, no item count: %v", path, rec.Code, err)
		}
		if got := strings.Count(rec.Body.String(), "<Item>") - strings.Count(rec.Body.String(), "<UrlPrevious>"); got != n {
			t.Errorf("%s: ItemCount %d, but %d items", path, n, got)
		}
		return n
	}
	jsonCount := func(path string) int {
		t.Helper()
		rec := f.do(path, jsonAuth(testRID))
		var doc struct {
			Content struct {
				Entries []json.RawMessage `json:"entries"`
			} `json:"content"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, %v", path, rec.Code, err)
		}
		return len(doc.Content.Entries)
	}

	for _, c := range []struct {
		prefix string
		radio  store.Radio
		count  func(path string) int
	}{
		{"/xml", f.radio, xmlCount},
		{"/frontiersmart", jsonRadio, jsonCount},
	} {
		for _, size := range []int{perList, 20} {
			cat, err := f.st.CreateCategory(ctx, c.radio.ID, fmt.Sprintf("Category %d", size), false)
			if err != nil {
				t.Fatal(err)
			}
			for i := range size {
				if _, err := f.st.CreateItem(ctx, c.radio.ID, store.ItemInput{Kind: store.KindStation, Type: "radio",
					Name: fmt.Sprintf("In %d", i), URL: "https://example.com/a.mp3", CategoryID: &cat.ID}); err != nil {
					t.Fatal(err)
				}
			}
			want := min(size, radioapi.MaxDisplayItems)
			if n := c.count(fmt.Sprintf("%s/category/%d", c.prefix, cat.ID)); n != want {
				t.Errorf("%s: category of %d stations lists %d, want %d", c.prefix, size, n, want)
			}
		}
		// the section has only the two categories until there are stations without one
		if n := c.count(c.prefix + "/stations"); n != 2 {
			t.Errorf("%s: section lists %d entries, want the 2 categories", c.prefix, n)
		}
		for i := range perList {
			if _, err := f.st.CreateItem(ctx, c.radio.ID, store.ItemInput{Kind: store.KindStation, Type: "radio",
				Name: fmt.Sprintf("Out %d", i), URL: "https://example.com/a.mp3"}); err != nil {
				t.Fatal(err)
			}
		}
		if n := c.count(c.prefix + "/stations"); n != radioapi.MaxDisplayItems {
			t.Errorf("%s: long section lists %d entries, want %d", c.prefix, n, radioapi.MaxDisplayItems)
		}
	}
}
