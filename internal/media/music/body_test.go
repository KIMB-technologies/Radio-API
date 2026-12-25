package music

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"testing"
	"time"
)

// testFile describes a fake MP3 file of a test share.
type testFile struct {
	name  string
	size  int
	id3   int  // size of the ID3v2 tag at the start, 0 for none
	xing  bool // a Xing header frame follows the tag
	tag   bool // an ID3v1 tag ends the file
	fails bool // the source cannot open the file
	short int  // if > 0, the source sends only this many bytes
}

// rawFile returns the bytes of the file as stored on the share.
func rawFile(f testFile) []byte {
	b := bytes.Repeat([]byte{0xaa}, f.size)
	if f.id3 > 0 {
		copy(b, "ID3\x03\x00\x00")
		n := f.id3 - 10
		b[6], b[7], b[8], b[9] = byte(n>>21)&0x7f, byte(n>>14)&0x7f, byte(n>>7)&0x7f, byte(n)&0x7f
		for i := 10; i < f.id3; i++ {
			b[i] = 0x55
		}
	}
	frame := testMP3Frame()
	if f.xing {
		frame = xingFrameBytes()
	}
	copy(b[f.id3:], frame)
	if f.tag {
		copy(b[f.size-tagLen:], "TAG")
	}
	return b
}

// expectedFile returns the bytes that the stream must send for the file: the raw bytes with the
// payload of the tag, the Xing frame and the ID3v1 tag zeroed. Written out here, independent of the
// analysis in the code.
func expectedFile(f testFile) []byte {
	b := rawFile(f)
	zero := func(from, to int) {
		for i := from; i < to; i++ {
			b[i] = 0
		}
	}
	if f.id3 > 0 {
		zero(10, f.id3)
	}
	if f.xing {
		zero(f.id3, f.id3+417)
	}
	if f.tag {
		zero(f.size-tagLen, f.size)
	}
	if f.fails {
		return make([]byte, f.size)
	}
	if f.short > 0 {
		return append(b[:f.short:f.short], make([]byte, f.size-f.short)...)
	}
	return b
}

// testShare returns a session of the files in reverse order and their source.
func testShare(t *testing.T, files []testFile) (*Session, Source, []byte) {
	t.Helper()
	data := map[string][]byte{}
	var list []File
	var expected []byte
	for _, f := range files {
		url := "http://share.test/" + f.name
		list = append(list, File{Name: f.name, URL: url, Size: int64(f.size)})
		if !f.fails {
			data[url] = rawFile(f)
			if f.short > 0 {
				data[url] = data[url][:f.short]
			}
		}
	}
	// the reverse order: the last file of the list is played first
	reverse := func(n int, swap func(i, j int)) {
		for i := 0; i < n/2; i++ {
			swap(i, n-1-i)
		}
	}
	s := NewSession(Key{Radio: 1, Station: 2}, KindMP3, list, time.Unix(0, 0), reverse)
	for i := len(files) - 1; i >= 0; i-- {
		expected = append(expected, expectedFile(files[i])...)
	}
	src := func(ctx context.Context, url string, offset int64) (io.ReadCloser, error) {
		d, ok := data[url]
		if !ok {
			return nil, errors.New("no such file")
		}
		if offset > int64(len(d)) {
			offset = int64(len(d))
		}
		return io.NopCloser(bytes.NewReader(d[offset:])), nil
	}
	return s, src, expected
}

var shareFiles = []testFile{
	{name: "a.mp3", size: 3000, id3: 300, xing: true, tag: true},
	{name: "b.mp3", size: 2500},
	{name: "c.mp3", size: 4000, id3: 150, tag: true},
	{name: "bad.mp3", size: 1000, fails: true},
}

func readAll(t *testing.T, r io.ReadCloser) []byte {
	t.Helper()
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return b
}

func TestBodyFullStream(t *testing.T) {
	s, src, expected := testShare(t, shareFiles)
	cycle := int64(len(expected))
	if s.cycle != cycle {
		t.Fatalf("cycle = %d, want %d", s.cycle, cycle)
	}
	// the stream repeats the files: three passes are enough to check the join
	want := bytes.Repeat(expected, 3)
	got := readAll(t, Body(context.Background(), src, s, 0, 3*cycle))
	if !bytes.Equal(got, want) {
		t.Fatalf("stream differs: got %d bytes, want %d", len(got), len(want))
	}
}

func TestBodyFromOffsetMatchesStream(t *testing.T) {
	s, src, expected := testShare(t, shareFiles)
	cycle := int64(len(expected))
	stream := bytes.Repeat(expected, 2)
	// offsets inside files, at file starts and ends, and in the tags
	for from := int64(0); from < cycle; from += 97 {
		got := readAll(t, Body(context.Background(), src, s, from, from+1500))
		if !bytes.Equal(got, stream[from:from+1500]) {
			t.Fatalf("from %d: bytes differ from the stream", from)
		}
	}
	for _, from := range []int64{0, 299, 300, 3000, 5499, 5500, 9999} {
		got := readAll(t, Body(context.Background(), src, s, from, 2*cycle))
		if !bytes.Equal(got, stream[from:2*cycle]) {
			t.Fatalf("from %d to the end: bytes differ", from)
		}
	}
}

func TestBodyTotalAndEnd(t *testing.T) {
	s, _, _ := testShare(t, shareFiles)
	cycle := s.cycle
	if s.Total()%cycle != 0 || s.Total() > MaxLength || s.Total() <= MaxLength-cycle {
		t.Fatalf("total = %d: want whole passes under MaxLength (cycle %d)", s.Total(), cycle)
	}
	// a request past the end ends at the end of the stream
	_, src, _ := testShare(t, shareFiles)
	got := readAll(t, Body(context.Background(), src, s, s.Total()-10, s.Total()+100))
	if len(got) != 10 {
		t.Errorf("tail of the stream: %d bytes, want 10", len(got))
	}
}

func TestBodyShortFileKeepsLength(t *testing.T) {
	files := []testFile{
		{name: "one.mp3", size: 2000, short: 1500},
		{name: "two.mp3", size: 500},
	}
	s, src, expected := testShare(t, files)
	got := readAll(t, Body(context.Background(), src, s, 0, s.cycle))
	if !bytes.Equal(got, expected) {
		t.Fatalf("short file: got %d bytes, want %d with zeros for the rest", len(got), len(expected))
	}
}

func TestBodyFailedFileIsSilence(t *testing.T) {
	// the failing file sends zeros for its whole length; the file after it is unchanged
	files := []testFile{
		{name: "x.mp3", size: 800, fails: true},
		{name: "y.mp3", size: 900, id3: 100, xing: true},
	}
	s, src, expected := testShare(t, files)
	got := readAll(t, Body(context.Background(), src, s, 0, s.cycle))
	if !bytes.Equal(got, expected) {
		t.Fatal("a failed file changed the stream")
	}
	// the reverse order plays y.mp3 (900 bytes) first, then the failed x.mp3
	if !bytes.Equal(got[900:1700], make([]byte, 800)) {
		t.Fatal("a failed file is not silence")
	}
}

func TestSessionLocate(t *testing.T) {
	s, _, expected := testShare(t, shareFiles)
	// the byte at each offset of one pass is in the file that holds it
	for off := int64(0); off < s.cycle; off += 251 {
		i, fileOff := s.locate(off)
		f := s.files[i]
		if fileOff < 0 || fileOff >= f.Size {
			t.Fatalf("offset %d: file %s, offset %d out of range", off, f.Name, fileOff)
		}
		if off < s.starts[i] || off >= s.starts[i+1] {
			t.Fatalf("offset %d: file %d starts at %d", off, i, s.starts[i])
		}
	}
	// a later pass maps to the same file
	i1, o1 := s.locate(5)
	i2, o2 := s.locate(s.cycle + 5)
	if i1 != i2 || o1 != o2 {
		t.Errorf("second pass maps to file %d/%d, want %d/%d", i2, o2, i1, o1)
	}
	_ = expected
}

// A share may claim a large file and send little of it. The rest is sent as zeros, but never held in memory.
func TestShortFileIsPaddedInParts(t *testing.T) {
	const size = 100 << 20
	s := NewSession(Key{Radio: 1, Station: 2}, KindMP3, []File{{Name: "a.mp3", URL: "u", Size: size}}, time.Unix(0, 0), noShuffle)
	src := func(context.Context, string, int64) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(testMP3Frame())), nil
	}
	body := Body(context.Background(), src, s, 0, size)
	defer body.Close()

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := io.ReadFull(body, make([]byte, 64<<10)); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 5<<20 {
		t.Errorf("%d bytes allocated for the first 64 KiB", got)
	}
	if n, err := io.Copy(io.Discard, body); err != nil || n != size-64<<10 {
		t.Errorf("rest of the stream: %d bytes, %v; want %d", n, err, size-64<<10)
	}
}

// A file that cannot be played is asked for maxFailures times, then not before failPause is over. The other files play.
func TestFailingFileIsSkipped(t *testing.T) {
	s, src, expected := testShare(t, shareFiles)
	now := time.Unix(0, 0)
	s.failures.now = func() time.Time { return now }
	asked := map[string]int{}
	count := func(ctx context.Context, url string, offset int64) (io.ReadCloser, error) {
		asked[url]++
		return src(ctx, url, offset)
	}
	const passes = 10
	play := func() {
		t.Helper()
		got := readAll(t, Body(context.Background(), count, s, 0, passes*int64(len(expected))))
		if !bytes.Equal(got, bytes.Repeat(expected, passes)) {
			t.Fatal("the stream differs")
		}
	}
	play()
	if bad, good := asked["http://share.test/bad.mp3"], asked["http://share.test/a.mp3"]; bad != maxFailures || good != passes {
		t.Errorf("asked %d times for the bad file and %d times for a good one, want %d and %d", bad, good, maxFailures, passes)
	}
	now = now.Add(failPause)
	play()
	if bad := asked["http://share.test/bad.mp3"]; bad != maxFailures+1 {
		t.Errorf("asked %d times after the pause, want %d", bad, maxFailures+1)
	}
}

// A stream without a file that plays ends. It starts again after the pause, when the share works again.
func TestStreamOfFailingFilesEnds(t *testing.T) {
	s, src, _ := testShare(t, []testFile{{name: "a.mp3", size: 1}, {name: "b.mp3", size: 1000}})
	now := time.Unix(0, 0)
	s.failures.now = func() time.Time { return now }
	down, asked := true, 0
	share := func(ctx context.Context, url string, offset int64) (io.ReadCloser, error) {
		asked++
		if down {
			return nil, errors.New("share is down")
		}
		return src(ctx, url, offset)
	}
	b, err := io.ReadAll(Body(context.Background(), share, s, 0, s.Total()))
	if !errors.Is(err, errNoFile) || asked != 2*maxFailures || len(b) != maxFailures*1001 {
		t.Errorf("read %d bytes with %d requests, %v", len(b), asked, err)
	}
	down = false
	now = now.Add(failPause)
	if b := readAll(t, Body(context.Background(), share, s, 0, 1001)); bytes.Count(b, []byte{0xaa}) == 0 {
		t.Error("only zeros after the share is back")
	}
}

// A radio that hangs up while a file is opened is no failure of the file.
func TestHangUpIsNoFailure(t *testing.T) {
	s, _, _ := testShare(t, []testFile{{name: "a.mp3", size: 1000}})
	for _, from := range []int64{0, 500} {
		for range maxFailures {
			ctx, cancel := context.WithCancel(context.Background())
			hangUp := func(ctx context.Context, _ string, _ int64) (io.ReadCloser, error) {
				cancel()
				return nil, ctx.Err()
			}
			r := Body(ctx, hangUp, s, from, 1000)
			r.Read(make([]byte, 10))
			r.Close()
		}
	}
	if s.failures.skip(0) {
		t.Error("the file is skipped")
	}
}
