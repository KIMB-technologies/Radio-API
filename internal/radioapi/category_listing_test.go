package radioapi

import (
	"context"
	"net/url"
	"testing"

	"kimb-technologies.eu/radio-api/internal/store"
)

// An item of a category is listed only in its category, not in the stations of its type. An item without a
// category is listed in the stations of its type, as in the legacy listDirectory.
func TestCategoryItemsOnlyInTheirCategory(t *testing.T) {
	c, st, rd := newTestEnv(t, fakeRadioBrowser())
	ctx := context.Background()

	cat, err := st.CreateCategory(ctx, rd.ID, "Nachrichten", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []store.ItemInput{
		{Kind: store.KindStation, Type: "radio", Name: "In Cat", URL: "http://stream.test/a.mp3", CategoryID: &cat.ID},
		{Kind: store.KindStation, Type: "radio", Name: "Plain", URL: "http://stream.test/b.mp3"},
	} {
		if _, err := st.CreateItem(ctx, rd.ID, in); err != nil {
			t.Fatal(err)
		}
	}

	root, err := c.Serve(ctx, rd, Request{Path: "/list", Query: url.Values{"tid": {"1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !hasEntry(root, "Plain") || hasEntry(root, "In Cat") {
		t.Errorf("stations root = %v, want Plain only", entryNames(root))
	}
	if !hasEntry(root, cat.Name) {
		t.Errorf("stations root = %v, want the category directory", entryNames(root))
	}

	inCat, err := c.Serve(ctx, rd, Request{Path: "/list", Query: url.Values{"tid": {"1"}, "cat": {cat.Name}}})
	if err != nil {
		t.Fatal(err)
	}
	if !hasEntry(inCat, "In Cat") || hasEntry(inCat, "Plain") {
		t.Errorf("category %s = %v, want In Cat only", cat.Name, entryNames(inCat))
	}
}

func hasEntry(p Page, name string) bool {
	for _, e := range p.Entries {
		if e.Name == name {
			return true
		}
	}
	return false
}
