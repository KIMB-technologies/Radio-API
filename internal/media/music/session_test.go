package music

import (
	"math"
	"testing"
	"time"
)

var noShuffle = func(n int, swap func(i, j int)) {}

func TestNewSessionFiltersAndLays(t *testing.T) {
	now := time.Unix(1000, 0)
	files := []File{
		{Name: "a.mp3", URL: "u1", Size: 100},
		{Name: "b.ogg", URL: "u2", Size: 100}, // not MP3 or AAC
		{Name: "c.mp3", URL: "u3", Size: 0},   // no size
		{Name: "d.mp3", URL: "u4", Size: 50},
		{Name: "e.aac", URL: "u5", Size: 70}, // another kind
	}
	s := NewSession(Key{Radio: 1, Station: 1000}, KindMP3, files, now, noShuffle)
	if len(s.files) != 2 || s.files[0].Name != "a.mp3" || s.files[1].Name != "d.mp3" {
		t.Fatalf("files = %+v, want a.mp3 and d.mp3", s.files)
	}
	if s.cycle != 150 {
		t.Errorf("cycle = %d, want 150", s.cycle)
	}
	if s.Total() != (MaxLength/150)*150 {
		t.Errorf("total = %d, want whole passes under MaxLength", s.Total())
	}
	if !s.Created.Equal(now) || s.Kind != KindMP3 || s.ID == "" {
		t.Errorf("session = %+v", s)
	}
}

func TestNewSessionShuffles(t *testing.T) {
	files := []File{{Name: "a.mp3", Size: 1}, {Name: "b.mp3", Size: 1}, {Name: "c.mp3", Size: 1}}
	reverse := func(n int, swap func(i, j int)) {
		for i := 0; i < n/2; i++ {
			swap(i, n-1-i)
		}
	}
	s := NewSession(Key{}, KindMP3, files, time.Now(), reverse)
	if s.files[0].Name != "c.mp3" || s.files[2].Name != "a.mp3" {
		t.Errorf("order = %v, want c, b, a", s.files)
	}
}

func TestNewSessionCapsLength(t *testing.T) {
	// two files that together exceed MaxLength: the second is left out
	files := []File{
		{Name: "a.mp3", Size: MaxLength - 10},
		{Name: "b.mp3", Size: 20},
	}
	s := NewSession(Key{}, KindMP3, files, time.Now(), noShuffle)
	if len(s.files) != 1 || s.Total() != MaxLength-10 {
		t.Errorf("files = %d, total = %d; want one file of %d bytes", len(s.files), s.Total(), MaxLength-10)
	}
}

func TestNewSessionSkipsOversizedFile(t *testing.T) {
	files := []File{
		{Name: "huge.mp3", Size: MaxLength + 1},
		{Name: "small.mp3", Size: 20},
		{Name: "endless.mp3", Size: math.MaxInt64}, // must not overflow
	}
	s := NewSession(Key{}, KindMP3, files, time.Now(), noShuffle)
	if len(s.files) != 1 || s.files[0].Name != "small.mp3" || s.Total() <= 0 {
		t.Fatalf("files = %+v, total %d; want small.mp3", s.files, s.Total())
	}
}

func TestNewSessionEmpty(t *testing.T) {
	s := NewSession(Key{}, KindMP3, []File{{Name: "a.ogg", Size: 5}}, time.Now(), noShuffle)
	if s.Total() != 0 || len(s.files) != 0 {
		t.Errorf("empty share: total %d, files %d", s.Total(), len(s.files))
	}
}

func TestCacheLifetime(t *testing.T) {
	c := NewCache()
	t0 := time.Unix(0, 0)
	key := Key{Radio: 1, Station: 1000}
	s := NewSession(key, KindMP3, []File{{Name: "a.mp3", Size: 9}}, t0, noShuffle)
	c.Put(s, t0)

	if got := c.Current(key, t0.Add(Lifetime-time.Second)); got != s {
		t.Fatal("session missing before its lifetime")
	}
	if got := c.ByID(s.ID, t0.Add(Lifetime-time.Second)); got != s {
		t.Fatal("session missing by ID before its lifetime")
	}
	if got := c.Current(key, t0.Add(Lifetime)); got != nil {
		t.Error("session alive after its lifetime")
	}
	if got := c.ByID(s.ID, t0.Add(Lifetime)); got != nil {
		t.Error("session alive by ID after its lifetime")
	}
	// other keys are separate
	if got := c.Current(Key{Radio: 2, Station: 1000}, t0); got != nil {
		t.Error("session of another radio found")
	}
}

func TestSessionAgeCountsFromCreation(t *testing.T) {
	t0 := time.Unix(0, 0)
	s := NewSession(Key{}, KindMP3, []File{{Name: "a.mp3", Size: 9}}, t0, noShuffle)
	if s.Expired(t0.Add(Lifetime - 1)) {
		t.Error("expired too early")
	}
	if !s.Expired(t0.Add(Lifetime)) {
		t.Error("not expired at the lifetime")
	}
}

func TestDominant(t *testing.T) {
	files := []File{{Name: "a.aac"}, {Name: "b.aac"}, {Name: "c.mp3"}, {Name: "d.ogg"}}
	if got := Dominant(files); got != KindAAC {
		t.Errorf("two AAC, one MP3: %v, want AAC", got)
	}
	if got := Dominant([]File{{Name: "a.aac"}, {Name: "b.mp3"}}); got != KindMP3 {
		t.Errorf("tie: %v, want MP3", got)
	}
	if got := Dominant(nil); got != KindMP3 {
		t.Errorf("no files: %v, want MP3", got)
	}
}

func TestCacheIsLimited(t *testing.T) {
	old := maxCachedFiles
	maxCachedFiles = 6 // two sessions of two files, each counted as one more
	defer func() { maxCachedFiles = old }()

	c := NewCache()
	t0 := time.Unix(0, 0)
	put := func(station, files int) *Session {
		var list []File
		for range files {
			list = append(list, File{Name: "a.mp3", Size: 9})
		}
		s := NewSession(Key{Radio: 1, Station: station}, KindMP3, list, t0, noShuffle)
		c.Put(s, t0)
		return s
	}
	first := put(1, 2)
	again := put(1, 2) // replaces the first as the current session
	third := put(2, 2)
	if c.ByID(first.ID, t0) != nil {
		t.Error("the oldest session is still there")
	}
	if c.Current(again.Key, t0) != again || c.Current(third.Key, t0) != third {
		t.Error("a newer session was dropped")
	}
	// a session above the limit is kept alone, so that its station can be played
	big := put(3, 10)
	if c.Current(big.Key, t0) != big || len(c.byID) != 1 || len(c.byKey) != 1 {
		t.Errorf("large session: %d by ID, %d by key; want it alone", len(c.byID), len(c.byKey))
	}
}
