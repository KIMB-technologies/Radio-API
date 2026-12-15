package store

import (
	"context"
	"fmt"
	"testing"
)

// browserID returns a valid 32 digit station ID for n.
func browserID(n int) string {
	return fmt.Sprintf("%032x", n)
}

func TestBrowserStationsAndLastStreams(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rd := newRadio(t, s)

	if err := s.UpsertBrowserStations(ctx, []BrowserStation{
		{UUID: browserID(1), Name: "One", URL: "https://example.com/1", FetchedAt: 10},
		{UUID: browserID(2), Name: "Two", URL: "https://example.com/2", FetchedAt: 10},
	}); err != nil {
		t.Fatal(err)
	}
	// A known station gets its data replaced.
	if err := s.UpsertBrowserStations(ctx, []BrowserStation{
		{UUID: browserID(1), Name: "One new", URL: "https://example.com/1b", Logo: "logo", Description: "desc", FetchedAt: 20},
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.AddLastStream(ctx, rd.ID, browserID(1), 100); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLastStream(ctx, rd.ID, browserID(2), 200); err != nil {
		t.Fatal(err)
	}
	// Playing station 1 again moves it to the front.
	if err := s.AddLastStream(ctx, rd.ID, browserID(1), 300); err != nil {
		t.Fatal(err)
	}

	list, err := s.ListLastStreams(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].UUID != browserID(1) || list[0].Name != "One new" ||
		list[0].Description != "desc" || list[0].FetchedAt != 20 || list[1].UUID != browserID(2) {
		t.Fatalf("last streams = %+v", list)
	}

	if err := s.AddLastStream(ctx, 99999, browserID(1), 1); err != ErrNotFound {
		t.Errorf("unknown radio: err = %v, want ErrNotFound", err)
	}
	if _, err := s.ListLastStreams(ctx, 99999); err != ErrNotFound {
		t.Errorf("list of unknown radio: err = %v, want ErrNotFound", err)
	}
}

func TestLastStreamsKeepNewest(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	rd := newRadio(t, s)

	const total = browserLastMax + 5
	stations := make([]BrowserStation, 0, total)
	for i := 1; i <= total; i++ {
		stations = append(stations, BrowserStation{UUID: browserID(i), Name: "S", URL: "https://example.com", FetchedAt: 1})
	}
	if err := s.UpsertBrowserStations(ctx, stations); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= total; i++ {
		if err := s.AddLastStream(ctx, rd.ID, browserID(i), int64(i)); err != nil {
			t.Fatal(err)
		}
	}

	list, err := s.ListLastStreams(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != browserLastMax {
		t.Fatalf("kept %d last streams, want %d", len(list), browserLastMax)
	}
	if list[0].UUID != browserID(total) || list[len(list)-1].UUID != browserID(total-browserLastMax+1) {
		t.Errorf("kept the wrong streams: first %s, last %s", list[0].UUID, list[len(list)-1].UUID)
	}
}
