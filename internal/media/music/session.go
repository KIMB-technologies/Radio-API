package music

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"sort"
	"sync"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/limit"
)

// Lifetime is how long a session lives, counted from its creation.
const Lifetime = 6 * time.Hour

// Reshuffle is the age from which a radio that starts again gets a new order. Younger sessions keep
// their order and start it again.
const Reshuffle = 3 * time.Hour

// MaxLength is the longest stream, in bytes. Some radio firmware reads lengths as 32 bit numbers.
const MaxLength = 1<<31 - 2

// Key identifies the stream of one station for one radio: each radio has its own order. Share is the link of the
// station, so a station with a new link starts a new session.
type Key struct {
	Radio, Station int
	Share          string
}

// File is one file of a share, as the stream plays it.
type File struct {
	Name string // the file name, its extension gives the kind
	URL  string // the download URL
	Size int64  // the size in bytes; a file without size is not played
}

// Session is the layout of one stream: the files in their shuffled order, and the byte offsets where
// each file starts. The order is fixed for the life of the session; the layout never changes after
// it is made, so streams that are still running keep their layout when the radio gets a new one.
type Session struct {
	ID      string
	Key     Key
	Kind    Kind
	Created time.Time

	files  []File
	starts []int64 // starts[i] is the offset of files[i] in one cycle; one more entry at the end
	cycle  int64   // the length of one pass over the files
	total  int64   // the length of the stream: the files repeated as often as fit under MaxLength

	failures *failures // the files that could not be played, shared by all streams of the session
}

// A file that could not be played maxFailures times in a row is skipped for failPause: it is sent as zeros without
// asking the share. Without this, a share with broken small files gets thousands of requests per second. The pause
// is short, so that the files play again soon after an outage of the share.
const (
	maxFailures = 3
	failPause   = time.Minute
)

// failures counts the failures of the files of a session, by their index.
type failures struct {
	mu   sync.Mutex
	now  func() time.Time
	list map[int]failure
}

type failure struct {
	count int // in a row
	last  time.Time
}

// skip reports whether file i is left out now.
func (f *failures) skip(i int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.skipped(f.list[i])
}

// skipAll reports whether all n files of the session are left out now.
func (f *failures) skipAll(n int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.list) < n {
		return false
	}
	for _, e := range f.list {
		if !f.skipped(e) {
			return false
		}
	}
	return true
}

func (f *failures) skipped(e failure) bool {
	return e.count >= maxFailures && f.now().Sub(e.last) < failPause
}

// add counts a failure of file i. It reports whether the file is skipped from now on.
func (f *failures) add(i int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := failure{count: f.list[i].count + 1, last: f.now()}
	f.list[i] = e
	return e.count >= maxFailures
}

// clear forgets the failures of file i, which plays.
func (f *failures) clear(i int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.list, i)
}

// NewSession lays out the files of kind kind into a new session. Files of another kind, without a
// size, or with a name that is not MP3 or AAC are left out. shuffle orders the files, as rand.Shuffle
// does. The order is repeated until the stream is as long as MaxLength allows, so the stream does
// not end after one pass. Files past MaxLength are left out.
func NewSession(key Key, kind Kind, files []File, now time.Time, shuffle func(n int, swap func(i, j int))) *Session {
	var usable []File
	for _, f := range files {
		if f.Size <= 0 {
			continue
		}
		if k, ok := KindOf(f.Name); !ok || k != kind {
			continue
		}
		usable = append(usable, f)
	}
	shuffle(len(usable), func(i, j int) { usable[i], usable[j] = usable[j], usable[i] })

	s := &Session{ID: newID(), Key: key, Kind: kind, Created: now, starts: []int64{0},
		failures: &failures{now: time.Now, list: map[int]failure{}}}
	for _, f := range usable {
		if s.cycle+f.Size > MaxLength {
			continue
		}
		s.files = append(s.files, f)
		s.cycle += f.Size
		s.starts = append(s.starts, s.cycle)
	}
	if s.cycle > 0 {
		s.total = s.cycle * (MaxLength / s.cycle)
	}
	return s
}

// Total is the length of the stream in bytes. It is 0 if the share has no playable file.
func (s *Session) Total() int64 {
	return s.total
}

// Files returns the files of one pass, in the order they are played.
func (s *Session) Files() []File {
	return append([]File(nil), s.files...)
}

// locate returns the index of the file that holds the byte off of the stream, and the offset of that
// byte in the file. off must be below Total.
func (s *Session) locate(off int64) (int, int64) {
	inCycle := off % s.cycle
	i := sort.Search(len(s.files), func(i int) bool { return s.starts[i+1] > inCycle })
	return i, inCycle - s.starts[i]
}

// Expired reports whether the session is older than Lifetime at time now.
func (s *Session) Expired(now time.Time) bool {
	return now.Sub(s.Created) >= Lifetime
}

// maxCachedFiles is how many files (name, url, size) all cached sessions hold together, at some 200
// bytes each. A session counts as one file more, so that small ones are limited too. A variable, so
// tests can lower it.
var maxCachedFiles = limit.Server(50_000)

// Cache keeps the sessions in memory. A session that is older than Lifetime is dropped, and so are the oldest
// ones when all sessions hold more than maxCachedFiles; a stream that is running keeps its session. The cache is
// not part of the JSON dump, as it is only a cache of the shares.
type Cache struct {
	mu    sync.Mutex
	byKey map[Key]*Session
	byID  map[string]*Session
	order []*Session // the sessions of byID, oldest first
	files int        // the files of all sessions, see maxCachedFiles
}

// NewCache returns an empty cache.
func NewCache() *Cache {
	return &Cache{byKey: make(map[Key]*Session), byID: make(map[string]*Session)}
}

// Current returns the live session of key, or nil if there is none.
func (c *Cache) Current(key Key, now time.Time) *Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep(now)
	return c.byKey[key]
}

// ByID returns the live session with the ID id, or nil if there is none.
func (c *Cache) ByID(id string, now time.Time) *Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep(now)
	return c.byID[id]
}

// Put makes s the current session of its key.
func (c *Cache) Put(s *Session, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep(now)
	c.byKey[s.Key] = s
	c.byID[s.ID] = s
	c.order = append(c.order, s)
	c.files += len(s.files) + 1
	for c.files > maxCachedFiles && len(c.order) > 1 {
		c.dropOldest()
	}
}

// dropOldest removes the oldest session. c.mu must be held.
func (c *Cache) dropOldest() {
	s := c.order[0]
	c.order = slices.Delete(c.order, 0, 1)
	c.files -= len(s.files) + 1
	delete(c.byID, s.ID)
	if c.byKey[s.Key] == s {
		delete(c.byKey, s.Key)
	}
}

// sweep drops the expired sessions. c.mu must be held.
func (c *Cache) sweep(now time.Time) {
	for len(c.order) > 0 && c.order[0].Expired(now) {
		c.dropOldest()
	}
}

// newID returns a random session ID: 16 random bytes in hex. It is only a restart marker, the radio
// token is what protects the stream.
func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("music: no random source: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// Dominant returns the kind of most of the files that are MP3 or AAC. A stream has one kind, so the
// other files are left out of the session. A tie, or no file of either kind, is MP3.
func Dominant(files []File) Kind {
	mp3, aac := 0, 0
	for _, f := range files {
		switch k, _ := KindOf(f.Name); k {
		case KindMP3:
			mp3++
		case KindAAC:
			aac++
		}
	}
	if aac > mp3 {
		return KindAAC
	}
	return KindMP3
}
