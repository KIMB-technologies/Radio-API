package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/music"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// adts returns count ADTS frames of 100 bytes filled with fill.
func adts(count int, fill byte) []byte {
	f := bytes.Repeat([]byte{fill}, 100)
	copy(f, []byte{0xff, 0xf1, 0x5c, 0x40, 100 >> 3, 100&7<<5 | 0x1f, 0xfc})
	return bytes.Repeat(f, count)
}

func mp3Frames(count int) []byte {
	f := make([]byte, 417)
	copy(f, []byte{0xff, 0xfb, 0x90, 0})
	return bytes.Repeat(f, count)
}

const id3Tag = "ID3\x04\x00\x00\x00\x00\x00\x03abc"

// tsPackets cuts data into transport stream packets of the track pid. The last one is filled up with an adaptation field.
func tsPackets(pid int, data []byte) []byte {
	var out []byte
	for i := 0; len(data) > 0; i++ {
		p := []byte{tsSync, byte(pid >> 8), byte(pid), 0x10 | byte(i&0xf)}
		if i == 0 {
			p[1] |= 0x40
		}
		if room := tsPacket - 4; len(data) < room {
			p[3] |= 0x20
			field := make([]byte, room-len(data))
			field[0] = byte(len(field) - 1)
			p = append(p, field...)
		}
		n := min(len(data), tsPacket-len(p))
		out = append(append(out, p...), data[:n]...)
		data = data[n:]
	}
	return out
}

// tsSegment returns a transport stream with a video and an audio track of the given type; the audio is in PES
// packets of 333 bytes, so frames go over their borders.
func tsSegment(streamType byte, audio []byte) []byte {
	section := func(table byte, body []byte) []byte {
		n := len(body) + 5 + 4
		s := append([]byte{0, table, 0xb0 | byte(n>>8), byte(n), 0, 1, 0xc1, 0, 0}, body...)
		return append(s, 0, 0, 0, 0) // the checksum is not read
	}
	out := tsPackets(0, section(0, []byte{0, 0, 0xe0, 0x10, 0, 1, 0xe1, 0x00})) // the network table, then program 1
	out = append(out, tsPackets(0x100, section(2, []byte{0xe1, 0x01, 0xf0, 0x00,
		0x1b, 0xe1, 0x01, 0xf0, 0x02, 9, 9, streamType, 0xe1, 0x02, 0xf0, 0x00}))...)
	for part := range slices.Chunk(audio, 333) {
		out = append(out, tsPackets(0x101, append([]byte{0, 0, 1, 0xe0, 0, 0, 0x80, 0, 0}, adts(3, 'v')...))...)
		out = append(out, tsPackets(0x102, append([]byte{0, 0, 1, 0xc0, 0, 0, 0x80, 0x80, 5, 1, 2, 3, 4, 5}, part...))...)
	}
	return out
}

func TestSegmentAudio(t *testing.T) {
	aac, mp3 := adts(20, 'a'), mp3Frames(5)
	outOfStep := append([]byte(nil), tsSegment(0x0f, aac)...)
	outOfStep = slices.Insert(outOfStep, 2*tsPacket, 1, 2, 3)
	twice := tsSegment(0x0f, aac)
	last := bytes.Clone(twice[len(twice)-tsPacket:])
	twice = append(twice, last...)
	for name, c := range map[string]struct {
		in, want []byte
		kind     music.Kind
	}{
		"aac":                  {aac, aac, music.KindAAC},
		"aac with a tag":       {append([]byte(id3Tag), aac...), aac, music.KindAAC},
		"mp3":                  {mp3, mp3, music.KindMP3},
		"ts with aac":          {tsSegment(0x0f, aac), aac, music.KindAAC},
		"ts with mp3":          {tsSegment(0x03, mp3), mp3, music.KindMP3},
		"ts out of step":       {outOfStep, aac, music.KindAAC},
		"ts packet sent twice": {twice, aac, music.KindAAC},
	} {
		got, kind, err := segmentAudio(bytes.NewReader(c.in))
		if err != nil || kind != c.kind || !bytes.Equal(got, c.want) {
			t.Errorf("%s: %d bytes of kind %d, %v; want %d of %d", name, len(got), kind, err, len(c.want), c.kind)
		}
	}
	for name, in := range map[string][]byte{
		"mp4":              []byte("\x00\x00\x00\x18styp" + strings.Repeat("x", 500)),
		"empty":            nil,
		"ts with ac3 only": tsSegment(0x81, aac),
		"ts without table": tsPackets(0x102, adts(9, 'a')),
	} {
		if got, _, err := segmentAudio(bytes.NewReader(in)); !errors.Is(err, errHLSFormat) {
			t.Errorf("%s: %d bytes, %v; want errHLSFormat", name, len(got), err)
		}
	}
	if _, _, err := segmentAudio(bytes.NewReader(make([]byte, maxSegmentAudio+10))); !errors.Is(err, errSegmentSize) {
		t.Errorf("large segment: %v", err)
	}
}

// FuzzSegmentAudio: a broken segment never ends the app.
func FuzzSegmentAudio(f *testing.F) {
	f.Add(tsSegment(0x0f, adts(5, 'a')))
	f.Add(append([]byte(id3Tag), adts(3, 'a')...))
	f.Fuzz(func(t *testing.T, data []byte) {
		audio, kind, err := segmentAudio(bytes.NewReader(data))
		if err == nil && (kind == 0 || len(audio) > len(data)) {
			t.Errorf("kind %d, %d bytes of %d", kind, len(audio), len(data))
		}
	})
}

// hlsHost serves the files, by path and query, and notes what was asked for. A file may be a function of the number of the request.
type hlsHost struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string]any // []byte, string or func(n int) string
	count map[string]int
	asked []string
}

func newHLSHost(t *testing.T, files map[string]any) *hlsHost {
	h := &hlsHost{files: files, count: map[string]int{}}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.asked = append(h.asked, r.URL.Path)
		h.count[r.URL.Path]++
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		}
		switch f := h.files[r.URL.Path].(type) {
		case []byte:
			w.Write(f)
		case string:
			io.WriteString(w, f)
		case func(int) string:
			io.WriteString(w, f(h.count[r.URL.Path]))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(h.Close)
	return h
}

func TestStreamJoinsHLS(t *testing.T) {
	t.Parallel()
	a, b, c := adts(10, 'a'), adts(10, 'b'), adts(10, 'c')
	all := string(a) + string(b) + string(c)
	const head = "#EXTM3U\r\n#EXT-X-TARGETDURATION:6\n#EXT-X-KEY:METHOD=NONE\n"
	files := map[string]any{
		"/a.aac": append([]byte(id3Tag), a...), "/b.aac": b, "/x/c.aac": c,
		"/a.ts": tsSegment(0x0f, a), "/b.ts": tsSegment(0x0f, b), "/c.ts": tsSegment(0x0f, c),
		"/1.mp3": mp3Frames(3), "/2.mp3": mp3Frames(4),
		// a frame goes on in the next segment
		"/half1.ts": tsSegment(0x0f, []byte(all[:1530])), "/half2.ts": tsSegment(0x0f, []byte(all[1530:])),
		"/packed.m3u8": head + "#EXTINF:6,\na.aac\n#EXTINF:6,\n/b.aac\n#EXTINF:6,\nx/c.aac\n#EXT-X-ENDLIST\n",
		"/ts.m3u8":     head + "#EXTINF:6,\na.ts\n#EXTINF:6,\nb.ts\n#EXTINF:6,\nc.ts\n#EXT-X-ENDLIST\n",
		"/half.m3u8":   head + "half1.ts\nhalf2.ts\n#EXT-X-ENDLIST\n",
		"/mp3.m3u8":    head + "1.mp3\n2.mp3\n#EXT-X-ENDLIST\n",
		"/gaps.m3u8":   head + "a.aac\ngone.aac\n1.mp3\n#EXT-X-GAP\nnever.aac\n#EXT-X-DISCONTINUITY\nb.ts\nc.ts\n#EXT-X-ENDLIST\n",
		"/master.m3u8": "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=9000,CODECS=\"mp4a.40.2\"\nlow.m3u8\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS=\"mp4a.40.2\"\ngone.m3u8\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=96000,CODECS=\"mp4a.40.2\"\nts.m3u8\n",
		"/list.m3u": "#EXTM3U\nmaster.m3u8\n",
	}
	host := newHLSHost(t, files)
	for path, want := range map[string]struct{ typ, body string }{
		"/packed.m3u8": {"audio/aac", all},
		"/ts.m3u8":     {"audio/aac", all},
		"/half.m3u8":   {"audio/aac", all},
		"/mp3.m3u8":    {"audio/mpeg", string(mp3Frames(7))},
		"/gaps.m3u8":   {"audio/aac", all},
		"/master.m3u8": {"audio/aac", all},
		"/list.m3u":    {"audio/aac", all},
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			for _, rng := range []string{"", "bytes=0-"} { // a stream has no ranges
				rec, err := play(host.URL+path, rng)
				if err != nil {
					t.Fatal(err)
				}
				if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != want.typ || rec.Header().Get("Content-Length") != "" {
					t.Errorf("code %d, header %v", rec.Code, rec.Header())
				}
				if rec.Body.String() != want.body {
					t.Errorf("%d bytes, want %d", rec.Body.Len(), len(want.body))
				}
			}
		})
	}
	t.Cleanup(func() { // after the parallel tests
		if slices.Contains(host.asked, "/never.aac") || slices.Contains(host.asked, "/low.m3u8") {
			t.Errorf("asked for a gap or the worst variant: %v", host.asked)
		}
	})
}

// TestStreamPassesHLS: HLS that cannot be joined reaches the radio unchanged, also a long playlist.
func TestStreamPassesHLS(t *testing.T) {
	const head = "#EXTM3U\n#EXT-X-TARGETDURATION:6\n"
	for name, text := range map[string]string{
		"mp4":        head + "#EXT-X-MAP:URI=\"init.mp4\"\n" + strings.Repeat("#EXTINF:6,\na.m4s\n", 5000),
		"encrypted":  head + "#EXT-X-KEY:METHOD=AES-128,URI=\"key\"\na.aac\n",
		"part":       head + "#EXT-X-BYTERANGE:100@0\na.aac\n",
		"no audio":   head + "page.html\n#EXT-X-ENDLIST\n",
		"no variant": "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=9000,CODECS=\"ac-3\"\nb.m3u8\n",
	} {
		host := newHLSHost(t, map[string]any{"/a.m3u8": text, "/page.html": "<p>"})
		rec, err := play(host.URL+"/a.m3u8", "")
		if err != nil || rec.Body.String() != text || rec.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" {
			t.Errorf("%s: %v, %d bytes, want the %d of the playlist", name, err, rec.Body.Len(), len(text))
		}
	}
}

func TestStreamHLSFailures(t *testing.T) {
	t.Parallel()
	const head = "#EXTM3U\n#EXT-X-TARGETDURATION:6\n"
	for name, text := range map[string]string{
		"no segments":      head,
		"no segments ever": head + "#EXT-X-ENDLIST\n",
		"segment is gone":  head + "gone.aac\n#EXT-X-ENDLIST\n",
		"local file":       head + "file:///etc/passwd\n#EXT-X-ENDLIST\n",
		"names itself":     "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\ngone.m3u8\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host := newHLSHost(t, map[string]any{"/a.m3u8": text})
			rec, err := play(host.URL+"/a.m3u8", "")
			if err == nil || rec.Body.Len() != 0 {
				t.Errorf("err %v, %d bytes; want an error and nothing written", err, rec.Body.Len())
			}
		})
	}
}

// TestStreamHLSLive: a live stream starts near the end of the playlist and goes on with its new segments, each once.
func TestStreamHLSLive(t *testing.T) {
	t.Parallel()
	files := map[string]any{}
	want := ""
	for i := range 12 {
		files[fmt.Sprintf("/%d.aac", i)] = adts(5, byte('a'+i))
		if i >= 2 && i != 7 {
			want += string(adts(5, byte('a'+i)))
		}
	}
	window := func(from, to int) string {
		s := fmt.Sprintf("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", from)
		for i := from; i <= to; i++ {
			s += fmt.Sprintf("#EXTINF:1,\n%d.aac?n=%d\n", i, i)
		}
		return s
	}
	files["/live.m3u8"] = func(n int) string {
		switch n {
		case 1:
			return window(0, 4) // starts at 2
		case 2:
			return window(0, 3) // an older one of another server
		case 3:
			return window(2, 6)
		case 4:
			return window(8, 9) // 7 was missed
		}
		return window(8, 11) + "#EXT-X-ENDLIST\n"
	}
	host := newHLSHost(t, files)
	rec, err := play(host.URL+"/live.m3u8", "")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != want {
		t.Errorf("%d bytes, want %d; asked for %v", rec.Body.Len(), len(want), host.asked)
	}
}

// TestHLSRestart: a playlist that counts from the start again is followed.
func TestHLSRestart(t *testing.T) {
	list := func(from, n int64) (p hlsPlaylist) {
		for i := range n {
			p.segments = append(p.segments, hlsSegment{number: from + i})
		}
		return p
	}
	b := &hlsBody{}
	b.take(list(1000, 5))
	if len(b.queue) != hlsLiveSegments || b.next != 1005 {
		t.Fatalf("start: %d segments, next %d", len(b.queue), b.next)
	}
	b.take(list(998, 5))
	if len(b.queue) != hlsLiveSegments {
		t.Error("an older playlist adds segments")
	}
	b.take(list(0, 5))
	if len(b.queue) != 2*hlsLiveSegments || b.next != 5 || !b.queue[3].cut || b.queue[4].cut {
		t.Errorf("restart: %+v, next %d", b.queue, b.next)
	}
}

// TestHLSEndsWithTheRadio: a live stream that waits ends when the radio leaves.
func TestHLSEndsWithTheRadio(t *testing.T) {
	t.Parallel()
	host := newHLSHost(t, map[string]any{"/a.aac": adts(5, 'a'), "/a.m3u8": "#EXTM3U\n#EXT-X-TARGETDURATION:60\na.aac\n"})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	defer cancel()
	begin := time.Now()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/stream", nil).WithContext(ctx)
	if err := Stream(rec, req, outbound.NewClient(true), host.URL+"/a.m3u8"); err != nil {
		t.Fatal(err)
	}
	if rec.Body.Len() != 500 || time.Since(begin) > 5*time.Second {
		t.Errorf("%d bytes after %v", rec.Body.Len(), time.Since(begin))
	}
}

func TestHLSVariants(t *testing.T) {
	base, _ := url.Parse("https://e.org/dir/master.m3u8")
	inf := func(attributes, address string) string {
		return "#EXT-X-STREAM-INF:" + attributes + "\n" + address + "\n"
	}
	text := "#EXTM3U\n" +
		`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="snd",NAME="a, b",URI="sound.m3u8"` + "\n" +
		inf(`BANDWIDTH=900000,CODECS="avc1.4d401f,mp4a.40.2",RESOLUTION=640x360`, "video-big.m3u8") +
		inf(`BANDWIDTH=500000,RESOLUTION=320x180`, "video-small.m3u8") +
		inf(`BANDWIDTH=450000,CODECS="mp4a.40.2"`, "too-much.m3u8") +
		inf(`BANDWIDTH=64000,CODECS="mp4a.40.5"`, "/low.m3u8") +
		inf(`BANDWIDTH=320000`, "https://f.org/high.m3u8") +
		inf(`BANDWIDTH=330000,CODECS="ec-3"`, "dolby.m3u8") +
		inf(`BANDWIDTH=300000,CODECS="avc1.4d401f,mp4a.40.2",AUDIO="snd"`, "video.m3u8")
	got, isMaster := hlsVariants([]byte(text), base)
	want := []string{"https://f.org/high.m3u8", "https://e.org/dir/sound.m3u8", "https://e.org/low.m3u8",
		"https://e.org/dir/too-much.m3u8", "https://e.org/dir/video-small.m3u8", "https://e.org/dir/video-big.m3u8"}
	if !isMaster || !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, isMaster := hlsVariants([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:6\na.ts\n"), base); isMaster {
		t.Error("a playlist of segments is taken for one of variants")
	}
}

// TestHeadOfALiveStream: a HEAD request gets the header and ends, although the stream has no end.
func TestHeadOfALiveStream(t *testing.T) {
	t.Parallel()
	host := newHLSHost(t, map[string]any{"/a.aac": adts(5, 'a'), "/a.m3u8": "#EXTM3U\n#EXT-X-TARGETDURATION:60\na.aac\n"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := Stream(w, r, outbound.NewClient(true), host.URL+"/a.m3u8"); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Head(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Content-Type") != "audio/aac" {
		t.Errorf("header %v", resp.Header)
	}
}
