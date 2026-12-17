package radioapi

import (
	"context"
	"net/url"
	"testing"

	"kimb-technologies.eu/radio-api/internal/store"
)

func TestStartPageIsNotEmpty(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())

	p, err := c.Serve(context.Background(), rd, Request{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) == 0 {
		t.Fatal("start page has no entries")
	}
}

func TestListShowsStoredStation(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	ctx := context.Background()

	if _, err := c.store.CreateItem(ctx, rd.ID, store.ItemInput{
		Kind: store.KindStation,
		Type: "radio",
		Name: "Test FM",
		URL:  "http://stream.test/test.mp3",
	}); err != nil {
		t.Fatal(err)
	}

	p, err := c.Serve(ctx, rd, Request{Path: "/list", Query: url.Values{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Entries {
		if e.Name == "Test FM" {
			return
		}
	}
	t.Fatalf("list entries = %v, want Test FM", entryNames(p))
}

func TestListFiltersCategoryWithAnyCharacters(t *testing.T) {
	c, rd := newTestCore(t, fakeRadioBrowser())
	ctx := context.Background()

	cat, err := c.store.CreateCategory(ctx, rd.ID, "Nachrichten & Wörter", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []store.ItemInput{
		{Kind: store.KindStation, Type: "radio", Name: "In Cat", URL: "http://stream.test/a.mp3", CategoryID: &cat.ID},
		{Kind: store.KindStation, Type: "radio", Name: "Other", URL: "http://stream.test/b.mp3"},
	} {
		if _, err := c.store.CreateItem(ctx, rd.ID, in); err != nil {
			t.Fatal(err)
		}
	}

	start, err := c.Serve(ctx, rd, Request{})
	if err != nil {
		t.Fatal(err)
	}
	var link string
	for _, e := range start.Entries {
		if e.Name == cat.Name {
			link = e.URL
		}
	}
	u, err := url.Parse(link)
	if err != nil || u.Query().Get("cat") != cat.Name {
		t.Fatalf("favorite link = %q, want an encoded cat=%q", link, cat.Name)
	}

	p, err := c.Serve(ctx, rd, Request{Path: "/list", Query: u.Query()})
	if err != nil {
		t.Fatal(err)
	}
	if names := entryNames(p); len(names) != 1 || names[0] != "In Cat" {
		t.Fatalf("category list = %v, want [In Cat]", names)
	}
}
