package ownstreams

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseReadsEntries(t *testing.T) {
	body := []byte(`[
		{"name":"Live A","url":"http://stream.example.com/live.m3u","live":true,"proxy":false,"logo":"https://stream.example.com/logo.png"},
		{"name":"File B","url":"https://stream.example.com/file.mp3","live":false,"proxy":true}
	]`)
	got, cut, err := Parse(body)
	if err != nil || cut != 0 {
		t.Fatalf("Parse: cut %d, err %v", cut, err)
	}
	want := []Stream{
		{ID: 1, Name: "Live A", URL: "http://stream.example.com/live.m3u", Live: true, Logo: "https://stream.example.com/logo.png"},
		{ID: 2, Name: "File B", URL: "https://stream.example.com/file.mp3", Live: false, Proxy: true},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Parse = %+v, want %+v", got, want)
	}
}

func TestParseDefaults(t *testing.T) {
	got, _, err := Parse([]byte(`[{"name":"Only name","url":"https://e.org/a.mp3"}]`))
	if err != nil {
		t.Fatal(err)
	}
	s := got[0]
	if !s.Live || s.Proxy || s.Logo != "" {
		t.Errorf("defaults: live %v proxy %v logo %q; want live true, proxy false, no logo", s.Live, s.Proxy, s.Logo)
	}
}

func TestParseWrongTypesGiveDefaults(t *testing.T) {
	// as the legacy app: a wrong type is the default, the entry is kept
	got, _, err := Parse([]byte(`[{"name":"X","url":"https://e.org/a.mp3","live":"false","proxy":1,"logo":42}]`))
	if err != nil {
		t.Fatal(err)
	}
	s := got[0]
	if !s.Live || s.Proxy || s.Logo != "" || s.URL == "" {
		t.Errorf("got %+v, want the defaults and the URL kept", s)
	}
}

func TestParseInvalidURLKeepsSlot(t *testing.T) {
	got, _, err := Parse([]byte(`[
		{"name":"Broken","url":"ftp://e.org/a.mp3"},
		{"url":"https://e.org/b.mp3"},
		"not an object",
		{"name":"Fine","url":"https://e.org/c.mp3"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d entries, want 4 (an invalid entry keeps its ID)", len(got))
	}
	if got[0].URL != "" || got[0].Name != "(url invalid!)Broken" {
		t.Errorf("ftp entry = %+v", got[0])
	}
	if got[2].URL != "" || got[2].ID != 3 {
		t.Errorf("non-object entry = %+v", got[2])
	}
	if got[3].ID != 4 || got[3].URL != "https://e.org/c.mp3" {
		t.Errorf("entry after the invalid ones = %+v, want ID 4", got[3])
	}
}

func TestParseCutsAtMaxStreams(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < MaxStreams+3; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"name":"n%d","url":"https://e.org/%d.mp3"}`, i, i)
	}
	b.WriteString("]")
	got, cut, err := Parse([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != MaxStreams || cut != 3 || got[len(got)-1].ID != MaxStreams {
		t.Errorf("len %d, cut %d, last ID %d; want %d, 3, %d", len(got), cut, got[len(got)-1].ID, MaxStreams, MaxStreams)
	}
}

func TestParseEmptyAndInvalid(t *testing.T) {
	if got, _, err := Parse([]byte(`[]`)); err != nil || len(got) != 0 {
		t.Errorf("empty list: %v, %v", got, err)
	}
	for _, body := range []string{`{"name":"x"}`, `not json`, `"text"`, ``} {
		if _, _, err := Parse([]byte(body)); err == nil {
			t.Errorf("Parse(%q): no error", body)
		}
	}
}

// listServer answers with the body and counts the requests; status and body can be changed while it runs.
type listServer struct {
	hits   atomic.Int32
	status atomic.Int32
	body   atomic.Value
}

func newListServer(t *testing.T, body string) (*listServer, *httptest.Server) {
	t.Helper()
	ls := &listServer{}
	ls.status.Store(http.StatusOK)
	ls.body.Store(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ls.hits.Add(1)
		w.WriteHeader(int(ls.status.Load()))
		fmt.Fprint(w, ls.body.Load().(string))
	}))
	t.Cleanup(srv.Close)
	return ls, srv
}

func TestLoaderCachesTheList(t *testing.T) {
	ls, srv := newListServer(t, `[{"name":"A","url":"https://e.org/a.mp3"}]`)
	l := NewLoader(srv.URL, srv.Client(), time.Minute)

	for i := 0; i < 3; i++ {
		got, err := l.List(context.Background())
		if err != nil || len(got) != 1 || got[0].Name != "A" {
			t.Fatalf("List %d: %v, %v", i, got, err)
		}
	}
	if n := ls.hits.Load(); n != 1 {
		t.Errorf("list fetched %d times, want once within the lifetime", n)
	}
}

func TestLoaderRefetchesAfterLifetime(t *testing.T) {
	ls, srv := newListServer(t, `[{"name":"A","url":"https://e.org/a.mp3"}]`)
	l := NewLoader(srv.URL, srv.Client(), 20*time.Millisecond)
	if _, err := l.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	ls.body.Store(`[{"name":"B","url":"https://e.org/b.mp3"}]`)
	time.Sleep(40 * time.Millisecond)
	got, err := l.List(context.Background())
	if err != nil || len(got) != 1 || got[0].Name != "B" {
		t.Errorf("after the lifetime: %v, %v; want B", got, err)
	}
}

func TestLoaderKeepsLastListOnFailure(t *testing.T) {
	ls, srv := newListServer(t, `[{"name":"A","url":"https://e.org/a.mp3"}]`)
	l := NewLoader(srv.URL, srv.Client(), 20*time.Millisecond)
	if _, err := l.List(context.Background()); err != nil {
		t.Fatal(err)
	}

	ls.status.Store(http.StatusInternalServerError)
	time.Sleep(40 * time.Millisecond)
	got, err := l.List(context.Background())
	if err == nil {
		t.Error("a failed fetch gives no error")
	}
	if len(got) != 1 || got[0].Name != "A" {
		t.Errorf("after a failure: %v, want the last list", got)
	}
	// the failure is not retried before the lifetime ends
	before := ls.hits.Load()
	if _, _ = l.List(context.Background()); ls.hits.Load() != before {
		t.Error("a failed list is fetched again before its lifetime ends")
	}
}

func TestLoaderFailureWithoutAnyListIsEmpty(t *testing.T) {
	ls, srv := newListServer(t, `{"not":"a list"}`)
	l := NewLoader(srv.URL, srv.Client(), time.Minute)
	got, err := l.List(context.Background())
	if err == nil || len(got) != 0 {
		t.Errorf("List = %v, %v; want no entries and an error", got, err)
	}
	if ls.hits.Load() != 1 {
		t.Errorf("hits = %d, want 1", ls.hits.Load())
	}
}

// TestLoaderFinishesForAGoneCaller: a radio that hangs up while the list is fetched does not leave a failure in
// the cache, which would hide the own streams from all radios for the lifetime.
func TestLoaderFinishesForAGoneCaller(t *testing.T) {
	var hits atomic.Int64
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		cancel() // the caller is gone before the answer
		time.Sleep(20 * time.Millisecond)
		fmt.Fprint(w, `[{"name":"A","url":"https://e.org/a.mp3"}]`)
	}))
	defer srv.Close()
	l := NewLoader(srv.URL, srv.Client(), time.Minute)

	if _, err := l.List(ctx); err != nil {
		t.Errorf("the fetch ended with its caller: %v", err)
	}
	got, err := l.List(context.Background())
	if err != nil || len(got) != 1 || got[0].Name != "A" {
		t.Errorf("the next caller: %v, %v; want A", got, err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("list fetched %d times, want once", n)
	}
}
