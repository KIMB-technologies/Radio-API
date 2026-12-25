package limit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// get sends a request for owner (none when empty) and returns the answer with its body still open.
func get(t *testing.T, c *http.Client, url, owner string) (*http.Response, error) {
	t.Helper()
	ctx := context.Background()
	if owner != "" {
		ctx = WithOwner(ctx, owner)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c.Do(req)
}

func TestFetches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/", http.StatusFound)
		}
	}))
	defer srv.Close()
	f := NewFetches(1, 2, 20*time.Millisecond)
	c := f.Client(srv.Client())
	must := func(path, owner string) *http.Response {
		t.Helper()
		resp, err := get(t, c, srv.URL+path, owner)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	busy := func(owner string) {
		t.Helper()
		if _, err := get(t, c, srv.URL, owner); !errors.Is(err, ErrBusy) {
			t.Errorf("owner %q: err = %v, want ErrBusy", owner, err)
		}
	}

	// a redirect takes no second slot, so it works with one slot per owner
	a := must("/redirect", "a")
	busy("a")
	b := must("/", "b")
	busy("c") // the total is reached
	busy("")

	a.Body.Close()
	a.Body.Close() // closing twice gives one slot back
	c1 := must("/", "c")
	busy("a")
	b.Body.Close()
	c1.Body.Close()

	// a failed request gives its slot back too
	for range 3 {
		if _, err := get(t, c, "http://127.0.0.1:1/", "a"); err == nil || errors.Is(err, ErrBusy) {
			t.Fatalf("unreachable host: err = %v", err)
		}
	}
	if len(f.owners) != 0 || len(f.total) != 0 {
		t.Errorf("%d owners and %d slots are left", len(f.owners), len(f.total))
	}
}

func TestFetchesWaitForASlot(t *testing.T) {
	f := NewFetches(1, 1, time.Minute)
	ctx := WithOwner(context.Background(), "a")
	release, err := f.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(10*time.Millisecond, release)
	second, err := f.acquire(ctx)
	if err != nil {
		t.Fatalf("waiting fetch: %v", err)
	}
	defer second()

	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.acquire(gone); !errors.Is(err, context.Canceled) {
		t.Errorf("caller that is gone: err = %v, want context.Canceled", err)
	}
}

func TestStreamsStopTheOldest(t *testing.T) {
	s := NewStreams(2)
	bg := context.Background()
	first, doneFirst := s.Start(bg, 1)
	second, doneSecond := s.Start(bg, 1)
	other, doneOther := s.Start(bg, 2)
	third, doneThird := s.Start(bg, 1)
	if first.Err() == nil {
		t.Error("the oldest stream still runs")
	}
	if second.Err() != nil || third.Err() != nil || other.Err() != nil {
		t.Error("a stream was stopped that is not the oldest of its radio")
	}
	// a stream that ended makes room
	doneFirst()
	doneSecond()
	_, doneFourth := s.Start(bg, 1)
	if third.Err() != nil {
		t.Error("a stream was stopped below the limit")
	}
	doneThird()
	doneFourth()
	doneOther()
	if len(s.running) != 0 {
		t.Errorf("%d radios are left", len(s.running))
	}
}

// A fetch that does not wait takes a free slot, and fails at once when its owner or the server has none.
func TestWithoutWait(t *testing.T) {
	f := NewFetches(1, 2, time.Hour)
	a, b := WithOwner(context.Background(), "a"), WithOwner(context.Background(), "b")
	release, err := f.acquire(WithoutWait(a))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.acquire(WithoutWait(a)); !errors.Is(err, ErrBusy) {
		t.Errorf("second fetch of the owner: %v, want ErrBusy", err)
	}
	if _, err := f.acquire(b); err != nil {
		t.Fatal(err)
	}
	if _, err := f.acquire(WithoutWait(WithOwner(context.Background(), "c"))); !errors.Is(err, ErrBusy) {
		t.Errorf("fetch on a busy server: %v, want ErrBusy", err)
	}
	release()
	if _, err := f.acquire(WithoutWait(a)); err != nil {
		t.Errorf("after a release: %v", err)
	}
}
