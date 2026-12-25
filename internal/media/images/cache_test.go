package images

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/limit"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// logoServer serves one PNG logo at /logo.png and counts the requests to it.
func logoServer(t *testing.T, hits *atomic.Int32, delay time.Duration) *httptest.Server {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	logo := buf.Bytes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(delay)
		switch r.URL.Path {
		case "/logo.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(logo)
		case "/missing.png":
			http.NotFound(w, r)
		case "/text.png":
			w.Write([]byte("this is not an image"))
		case "/huge.png":
			w.Write(make([]byte, MaxDownload+1))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// newCache returns a cache in a new directory, which allows the local test server.
func newCache(t *testing.T, ttl time.Duration) (*Cache, string) {
	t.Helper()
	if !Available {
		t.Skip("the minimal build has no image cache")
	}
	dir := t.TempDir()
	c, err := New(dir, outbound.NewClient(true), ttl)
	if err != nil || c == nil {
		t.Fatalf("New = %v, %v", c, err)
	}
	return c, dir
}

func TestNewDisabled(t *testing.T) {
	c, err := New("", nil, time.Minute)
	if err != nil || c != nil || c.Enabled() {
		t.Errorf("New(\"\") = %v, %v; want a disabled cache", c, err)
	}
	if png, ok := c.Get(context.Background(), "http://x/a.png"); ok || png != nil {
		t.Error("disabled cache returned a logo")
	}
	if n, err := c.Clear(); err != nil || n != 0 {
		t.Errorf("Clear on disabled cache = %d, %v", n, err)
	}
}

func TestGetDownloadsOnce(t *testing.T) {
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	c, dir := newCache(t, time.Minute)
	ctx := context.Background()

	first, ok := c.Get(ctx, srv.URL+"/logo.png")
	if !ok {
		t.Fatal("first Get failed")
	}
	if _, err := png.Decode(bytes.NewReader(first)); err != nil {
		t.Fatalf("result is not a PNG: %v", err)
	}
	second, ok := c.Get(ctx, srv.URL+"/logo.png")
	if !ok || !bytes.Equal(first, second) {
		t.Error("second Get differs or failed")
	}
	if hits.Load() != 1 {
		t.Errorf("logo fetched %d times, want 1", hits.Load())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || !cacheFile.MatchString(entries[0].Name()) {
		t.Errorf("cache directory = %v, want one <sha1>.png file", entries)
	}
}

func TestConcurrentRequestsDownloadOnce(t *testing.T) {
	var hits atomic.Int32
	srv := logoServer(t, &hits, 50*time.Millisecond)
	c, _ := newCache(t, time.Minute)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := c.Get(context.Background(), srv.URL+"/logo.png"); !ok {
				t.Error("Get failed")
			}
		}()
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Errorf("logo fetched %d times by 10 requests, want 1", hits.Load())
	}
}

func TestFailuresAreRemembered(t *testing.T) {
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	c, _ := newCache(t, 200*time.Millisecond)
	ctx := context.Background()

	for _, path := range []string{"/missing.png", "/text.png", "/huge.png"} {
		hits.Store(0)
		if _, ok := c.Get(ctx, srv.URL+path); ok {
			t.Errorf("%s: Get succeeded", path)
		}
		if _, ok := c.Get(ctx, srv.URL+path); ok {
			t.Errorf("%s: second Get succeeded", path)
		}
		if hits.Load() != 1 {
			t.Errorf("%s: fetched %d times, want 1 (the failure is kept)", path, hits.Load())
		}
	}

	// after the lifetime of the failure the logo is tried again
	time.Sleep(250 * time.Millisecond)
	hits.Store(0)
	c.Get(ctx, srv.URL+"/missing.png")
	if hits.Load() != 1 {
		t.Errorf("after expiry: fetched %d times, want 1", hits.Load())
	}
}

func TestPrivateAddressesAreRefused(t *testing.T) {
	if !Available {
		t.Skip("the minimal build has no image cache")
	}
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	// the default client refuses local addresses (PROXY_LOCAL_RANGE = false)
	c, err := New(t.TempDir(), outbound.NewClient(false), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get(context.Background(), srv.URL+"/logo.png"); ok {
		t.Error("a logo at a local address was fetched")
	}
	if hits.Load() != 0 {
		t.Errorf("the local server was contacted %d times", hits.Load())
	}
}

func TestClearRemovesOnlyCacheFiles(t *testing.T) {
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	c, dir := newCache(t, time.Minute)
	ctx := context.Background()

	c.Get(ctx, srv.URL+"/logo.png")
	c.Get(ctx, srv.URL+"/missing.png") // a failure, forgotten by Clear
	keep := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(keep, []byte("not ours"), 0o600); err != nil {
		t.Fatal(err)
	}

	n, err := c.Clear()
	if err != nil || n != 1 {
		t.Fatalf("Clear = %d, %v; want 1 image removed", n, err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("Clear removed a file that is not a cached logo")
	}
	hits.Store(0)
	if _, ok := c.Get(ctx, srv.URL+"/logo.png"); !ok || hits.Load() != 1 {
		t.Errorf("after Clear the logo is downloaded again: ok=%v hits=%d", ok, hits.Load())
	}
	c.Get(ctx, srv.URL+"/missing.png")
	if hits.Load() != 2 {
		t.Error("Clear did not forget the failed download")
	}
}

// The default image must be a PNG, as it is served as it is.
func TestDefaultImageIsPNG(t *testing.T) {
	if _, err := png.Decode(bytes.NewReader(DefaultPNG)); err != nil {
		t.Fatalf("default image: %v", err)
	}
}

// TestCheckWritable: the health check fails when the cache directory is gone or read-only, and a disabled
// cache passes.
func TestCheckWritable(t *testing.T) {
	if !Available {
		t.Skip("minimal build: no cache")
	}
	if err := (*Cache)(nil).Check(); err != nil {
		t.Errorf("disabled cache: Check = %v, want nil", err)
	}

	dir := filepath.Join(t.TempDir(), "logos")
	c, err := New(dir, nil, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Check(); err != nil {
		t.Errorf("writable directory: Check = %v", err)
	}
	if err := c.Check(); err != nil {
		t.Errorf("second check: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("Check left %d files in the cache directory", len(entries))
	}

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.Check(); err == nil {
		t.Error("missing directory: Check gave no error")
	}

	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	ro := t.TempDir()
	c, err = New(ro, nil, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	if err := c.Check(); err == nil {
		t.Error("read-only directory: Check gave no error")
	}
}

// A logo that got no fetch slot is not remembered as failed.
func TestBusyIsNotAFailure(t *testing.T) {
	if !Available {
		t.Skip("the minimal build has no image cache")
	}
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	client := limit.NewFetches(1, 1, time.Millisecond).Client(outbound.NewClient(true))
	c, err := New(t.TempDir(), client, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Get(srv.URL + "/logo.png") // holds the only slot
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get(context.Background(), srv.URL+"/logo.png"); ok {
		t.Fatal("logo loaded without a slot")
	}
	resp.Body.Close()
	if _, ok := c.Get(context.Background(), srv.URL+"/logo.png"); !ok {
		t.Error("logo not loaded once the slot is free")
	}
}

// Requests that wait for the download of a broken logo take over its failure and do not download it again.
func TestParallelRequestsShareAFailure(t *testing.T) {
	var hits atomic.Int32
	srv := logoServer(t, &hits, 100*time.Millisecond)
	c, _ := newCache(t, time.Hour)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, ok := c.Get(context.Background(), srv.URL+"/missing.png"); ok {
				t.Error("a missing logo was found")
			}
		})
	}
	wg.Wait()
	if n := hits.Load(); n != 1 {
		t.Errorf("%d downloads, want 1", n)
	}
}
