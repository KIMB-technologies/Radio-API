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
