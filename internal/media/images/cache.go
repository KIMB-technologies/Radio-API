// Package images caches the logos of radios: it downloads a logo once, converts it to a 256x256 PNG and
// keeps the file in the cache directory, shared by all radios and users.
//
// Converting needs the image libraries, which only the full build has (see convert_full.go). The minimal
// build (tag minimal) has Available false and no cache.
package images

import (
	"bytes"
	"context"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/cache"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// DefaultPNG is the image of a radio without a logo, and of a logo that cannot be loaded. It is the
// legacy logo-default.png, embedded so that it is served without a file on disk.
//
//go:embed default.png
var DefaultPNG []byte

const (
	// MaxDownload is the largest logo file that is downloaded.
	MaxDownload = 5 << 20
	// downloadTimeout limits one download, whatever the request that started it did.
	downloadTimeout = 20 * time.Second
	// maxFailed is the size of the remembered failed downloads, in bytes.
	maxFailed = 4 << 20
)

var (
	// ErrUnavailable is returned by Convert in the minimal build.
	ErrUnavailable = errors.New("image processing is not part of this build")

	cacheFile = regexp.MustCompile(`^[0-9a-f]{40}\.png$`)
	tempFile  = regexp.MustCompile(`^tmp-.*\.part$`)
)

// Cache is the logo cache of one directory. A nil Cache is disabled.
type Cache struct {
	dir    string
	client *http.Client

	failed *cache.Cache[struct{}] // the URLs whose download failed

	mu       sync.Mutex
	inFlight map[string]*keyLock // file name -> lock of its download

	conversions *conversions
}

type keyLock struct {
	mu   sync.Mutex
	refs int
}

// New returns the cache in dir, which is created if needed. An empty dir, or the minimal build, gives a
// disabled cache (nil). client fetches the logos; ttl is how long a failed download is kept as failed.
func New(dir string, client *http.Client, ttl time.Duration) (*Cache, error) {
	if dir == "" || !Available {
		return nil, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("image cache: %w", err)
	}
	if err := writable(dir); err != nil {
		return nil, fmt.Errorf("image cache %s is not writable: %w", dir, err)
	}
	return &Cache{
		dir:      dir,
		client:   client,
		failed:   cache.NewLimited(ttl, maxFailed, func(url string, _ struct{}) int { return 100 + len(url) }),
		inFlight: map[string]*keyLock{},

		conversions: newConversions(),
	}, nil
}

// Enabled reports whether logos are cached: the cache exists.
func (c *Cache) Enabled() bool {
	return c != nil
}

// Check reports whether the cache directory can still be written to, for the health check. It writes nothing
// (see writable). A disabled cache passes.
func (c *Cache) Check() error {
	if c == nil {
		return nil
	}
	if err := writable(c.dir); err != nil {
		return fmt.Errorf("image cache %s is not writable: %w", c.dir, err)
	}
	return nil
}

// CheckConversions reports whether new logos can be converted, for the health check. It fails when all
// conversions are stuck, not when they are busy. A disabled cache passes.
func (c *Cache) CheckConversions() error {
	if c == nil {
		return nil
	}
	return c.conversions.check()
}

// Get returns the PNG of the logo at url: from the cache if it is there, else downloaded, converted and
// stored. ok is false if the logo cannot be loaded (no download, a failed download or conversion); the
// caller then serves DefaultPNG. A failure is remembered for the cache lifetime, so a broken logo is not
// fetched on every request.
func (c *Cache) Get(ctx context.Context, url string) (png []byte, ok bool) {
	if c == nil || url == "" {
		return nil, false
	}
	sum := sha1.Sum([]byte(url))
	name := hex.EncodeToString(sum[:]) + ".png"
	path := filepath.Join(c.dir, name)

	if data, err := os.ReadFile(path); err == nil {
		return data, true
	}
	if _, failed := c.failed.Get(url); failed {
		return nil, false
	}

	// One download per logo at a time; the others wait and then find the file.
	unlock := c.lock(name)
	defer unlock()
	if data, err := os.ReadFile(path); err == nil {
		return data, true
	}

	// A conversion that an earlier request gave up on is not started twice: a harmful logo takes one place only.
	// When all are stuck, a download would be for nothing.
	if c.conversions.isRunning(url) || c.conversions.check() != nil {
		return nil, false
	}

	// The download goes on even if the request that started it is gone, so it is not wasted.
	dlCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), downloadTimeout)
	defer cancel()
	data, err := c.download(dlCtx, url)
	if err == nil {
		// The download has closed its connection and so given back its slot of limit.Fetches: a conversion that
		// waits or hangs must not keep feeds and Radio-Browser from loading.
		// It stores its result itself, so a slow one is there for the next request.
		err = c.conversions.run(url, func() error {
			png, err := Convert(data)
			if err == nil {
				err = c.store(path, png)
			}
			if err != nil {
				c.failed.Set(url, struct{}{})
			}
			return err
		})
	}
	if err == nil {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		log.Printf("images: logo %s: %v", url, err)
		// a full limit of fetches or conversions says nothing about the logo, so it is tried again
		if !errors.Is(err, limit.ErrBusy) && !errors.Is(err, errNotConverted) {
			c.failed.Set(url, struct{}{})
		}
		return nil, false
	}
	return data, true
}

// download returns the logo file at url, as the host sends it.
func (c *Cache) download(ctx context.Context, url string) ([]byte, error) {
	resp, err := outbound.Fetch(ctx, c.client, http.MethodGet, url, http.Header{"Accept": {"image/*"}})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxDownload {
		return nil, fmt.Errorf("larger than %d bytes", MaxDownload)
	}
	return raw, nil
}

// store writes data to path through a temporary file, so a reader never sees a partial file.
func (c *Cache) store(path string, data []byte) error {
	tmp, err := os.CreateTemp(c.dir, "tmp-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, bytes.NewReader(data)); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Clear deletes the cached images and forgets the failed downloads. Only files of the cache's own names
// are removed, so other files in the directory stay. It returns the number of images removed.
func (c *Cache) Clear() (int, error) {
	if c == nil {
		return 0, nil
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		switch {
		case cacheFile.MatchString(e.Name()):
			if err := os.Remove(filepath.Join(c.dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return removed, err
			}
			removed++
		case tempFile.MatchString(e.Name()):
			os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
	c.failed.Clear()
	return removed, nil
}

// lock locks the download of one file name and returns the unlock function. Locks are dropped when unused.
func (c *Cache) lock(name string) func() {
	c.mu.Lock()
	kl := c.inFlight[name]
	if kl == nil {
		kl = &keyLock{}
		c.inFlight[name] = kl
	}
	kl.refs++
	c.mu.Unlock()

	kl.mu.Lock()
	return func() {
		kl.mu.Unlock()
		c.mu.Lock()
		kl.refs--
		if kl.refs == 0 {
			delete(c.inFlight, name)
		}
		c.mu.Unlock()
	}
}
