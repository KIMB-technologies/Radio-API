package proxy

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/music"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// The playlist of HLS lists short segments of the audio, and that of a live stream changes all the time. The newer
// radios play no HLS, so the proxy joins the segments to one stream, as a station without HLS sends it: AAC in ADTS
// frames or MP3. Nothing is decoded or encoded. A playlist whose segments cannot be joined this way (MP4 fragments,
// encrypted ones, parts of a file) is passed on as it is.

const (
	// maxHLSPlaylist is how much of a playlist of HLS is read. One of a long recording lists thousands of segments.
	maxHLSPlaylist = 2 << 20
	// maxHLSSegments is how many segments a playlist may have: a recording of a day has 14,400 of six seconds.
	maxHLSSegments = 50_000
	// hlsLiveSegments is how many segments before the end of its playlist a live stream starts. The specification
	// asks for a distance of three.
	hlsLiveSegments = 3
	// hlsMaxRate is the bandwidth (in bit/s) up to which the best variant of a stream is taken.
	hlsMaxRate = 400_000
	// maxHLSVariants is how many variants are looked at, the best first. A stream has a few.
	maxHLSVariants = 100
	// maxHLSFailures is how many segments may fail one after another before the stream ends.
	maxHLSFailures = 5
	// hlsSegmentTimeout is how long loading one segment may take, and hlsRetry the pause before the second try.
	hlsSegmentTimeout = 30 * time.Second
	hlsRetry          = time.Second
	// hlsMinReload and hlsMaxReload bound the time between two requests of the playlist.
	hlsMinReload = time.Second
	hlsMaxReload = time.Minute
	// hlsStall is how long a live stream may have no new segment before it ends.
	hlsStall = 90 * time.Second
)

// errHLSFormat means that the segments of a playlist cannot be joined to one stream.
var errHLSFormat = errors.New("this form of HLS cannot be joined to one stream")

// isHLS reports whether the playlist text is one of HLS: only these have tags that start with EXT-X.
func isHLS(text []byte) bool {
	return bytes.HasPrefix(text, []byte("#EXT-X-")) || bytes.Contains(text, []byte("\n#EXT-X-"))
}

// hlsSegment is one segment of a playlist.
type hlsSegment struct {
	// line is the address as the playlist has it, which may be relative to base. It is resolved when the segment is
	// loaded: a small playlist can name very many segments, and a long base in each of them would take all memory.
	line   string
	base   *url.URL
	number int64
	// cut is set if the audio does not go on from the segment before.
	cut bool
	// gap is set if the server has no data for the segment.
	gap bool
}

// hlsPlaylist is a playlist of segments.
type hlsPlaylist struct {
	segments []hlsSegment
	target   time.Duration // the longest duration of a segment
	ended    bool          // no segments will be added
}

// address returns the full address of the segment.
func (s hlsSegment) address() (string, error) {
	return resolve(s.base, s.line)
}

// parseHLS reads the playlist text, whose addresses may be relative to base. It returns errHLSFormat if its
// segments cannot be joined.
func parseHLS(text []byte, base *url.URL) (hlsPlaylist, error) {
	var p hlsPlaylist
	var next hlsSegment
	for line := range hlsLines(text) {
		tag, value, _ := strings.Cut(line, ":")
		switch tag {
		case "#EXT-X-TARGETDURATION":
			seconds, _ := strconv.ParseFloat(value, 64)
			p.target = time.Duration(min(max(seconds, 0), hlsMaxReload.Seconds()) * float64(time.Second))
		case "#EXT-X-MEDIA-SEQUENCE":
			next.number, _ = strconv.ParseInt(value, 10, 64)
		case "#EXT-X-DISCONTINUITY":
			next.cut = true
		case "#EXT-X-GAP":
			next.gap = true
		case "#EXT-X-ENDLIST":
			p.ended = true
		case "#EXT-X-MAP":
			return p, fmt.Errorf("%w: MP4 fragments", errHLSFormat)
		case "#EXT-X-BYTERANGE":
			return p, fmt.Errorf("%w: segments that are parts of a file", errHLSFormat)
		case "#EXT-X-KEY":
			if method := hlsAttributes(value)["METHOD"]; method != "NONE" {
				return p, fmt.Errorf("%w: encrypted with %q", errHLSFormat, method)
			}
		case "#EXT-X-STREAM-INF":
			return p, fmt.Errorf("%w: a list of variants instead of segments", errHLSFormat)
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if len(p.segments) == maxHLSSegments {
			return p, fmt.Errorf("the playlist has more than %d segments", maxHLSSegments)
		}
		next.line, next.base = line, base
		p.segments = append(p.segments, next)
		next = hlsSegment{number: next.number + 1}
	}
	return p, nil
}

// hlsLines returns the lines of text that are not empty.
func hlsLines(text []byte) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		lines := bufio.NewScanner(bytes.NewReader(text))
		lines.Buffer(nil, maxHLSPlaylist+1)
		for lines.Scan() {
			if line := strings.TrimSpace(lines.Text()); line != "" && !yield(line) {
				return
			}
		}
	}
}

// hlsAttributes reads the attributes of a tag: NAME=value,NAME="a value, with a comma".
func hlsAttributes(text string) map[string]string {
	out := map[string]string{}
	for text != "" {
		name, rest, ok := strings.Cut(text, "=")
		if !ok {
			break
		}
		var value string
		if quoted, isQuoted := strings.CutPrefix(rest, `"`); isQuoted {
			value, rest, _ = strings.Cut(quoted, `"`)
			_, text, _ = strings.Cut(rest, ",")
		} else {
			value, text, _ = strings.Cut(rest, ",")
		}
		out[strings.TrimSpace(name)] = strings.TrimSpace(value)
	}
	return out
}

// hlsVariant is one of the forms in which a stream is offered.
type hlsVariant struct {
	line  string // the address as the playlist has it
	rate  int
	video bool
}

// hlsVariants returns the addresses of the variants in the playlist text, the best one for a radio first: audio
// only, with the highest rate up to hlsMaxRate. One with video comes last, the smallest first, since the video is
// loaded for nothing. It returns no more than can be tried (maxPlaylistFetches), and nil if text is a playlist of
// segments.
func hlsVariants(text []byte, base *url.URL) (variants []string, isMaster bool) {
	groups := map[string]string{} // the address of an audio track that is apart from the video
	for line := range hlsLines(text) {
		if value, ok := strings.CutPrefix(line, "#EXT-X-MEDIA:"); ok {
			a := hlsAttributes(value)
			if a["TYPE"] == "AUDIO" && a["URI"] != "" && (groups[a["GROUP-ID"]] == "" || a["DEFAULT"] == "YES") {
				groups[a["GROUP-ID"]] = a["URI"]
			}
		}
	}

	var found []hlsVariant
	var info map[string]string // of the next address
	for line := range hlsLines(text) {
		if value, ok := strings.CutPrefix(line, "#EXT-X-STREAM-INF:"); ok {
			isMaster = true
			info = hlsAttributes(value)
			continue
		}
		if strings.HasPrefix(line, "#") || info == nil {
			continue
		}
		v := hlsVariant{line: line}
		v.rate, _ = strconv.Atoi(info["BANDWIDTH"])
		audio, video := hlsCodecs(info["CODECS"])
		v.video = video || info["RESOLUTION"] != ""
		if track := groups[info["AUDIO"]]; track != "" {
			v.line, v.video = track, false
		}
		info = nil
		if audio {
			found = append(found, v)
		}
	}
	slices.SortStableFunc(found, func(a, b hlsVariant) int {
		switch {
		case a.video != b.video:
			if a.video {
				return 1
			}
			return -1
		case !a.video && a.rate <= hlsMaxRate && b.rate <= hlsMaxRate:
			return b.rate - a.rate
		}
		return a.rate - b.rate
	})
	for _, v := range found[:min(len(found), maxHLSVariants)] {
		if len(variants) == maxPlaylistFetches {
			break
		}
		if address, err := resolve(base, v.line); err == nil && !slices.Contains(variants, address) {
			variants = append(variants, address)
		}
	}
	return variants, isMaster
}

// hlsCodecs reports whether the CODECS of a variant have audio that can be joined (AAC or MP3), and whether they
// have video. A variant that does not name its codecs may have it.
func hlsCodecs(codecs string) (audio, video bool) {
	if codecs == "" {
		return true, false
	}
	for c := range strings.SplitSeq(strings.ToLower(codecs), ",") {
		switch c = strings.TrimSpace(c); c {
		case "mp4a.40.2", "mp4a.40.5", "mp4a.40.29", "mp4a.40.34", "mp4a.69", "mp4a.6b", "mp3":
			audio = true
		default:
			for _, name := range []string{"avc", "hvc", "hev", "dvh", "vp0", "av01", "mp4v"} {
				video = video || strings.HasPrefix(c, name)
			}
		}
	}
	return audio, video
}

// openHLS returns the joined audio of the HLS playlist text, which resp answered. The first segment is loaded, so
// the answer has the type of the audio, and an error says that there is none.
func (o *opener) openHLS(ctx context.Context, text []byte, resp *http.Response) (*http.Response, error) {
	variants, isMaster := hlsVariants(text, resp.Request.URL)
	if !isMaster {
		return o.startHLS(ctx, text, resp.Request.URL, resp.Request.URL.String())
	}
	err := fmt.Errorf("%w: no variant with AAC or MP3", errHLSFormat)
	for _, address := range variants {
		var list []byte
		var base *url.URL
		if list, base, err = fetchHLS(func() (*http.Response, error) { return o.fetch(ctx, address, nil) }); err == nil {
			var audio *http.Response
			if audio, err = o.startHLS(ctx, list, base, address); err == nil {
				return audio, nil
			}
		}
		if ctx.Err() != nil || o.fetches >= maxPlaylistFetches {
			break
		}
	}
	return nil, err
}

// startHLS returns the joined audio of the playlist of segments text, which is at address and was read from base
// (after redirects).
func (o *opener) startHLS(ctx context.Context, text []byte, base *url.URL, address string) (*http.Response, error) {
	list, err := parseHLS(text, base)
	if err != nil {
		return nil, err
	}
	b := &hlsBody{ctx: ctx, client: o.client, address: address, loaded: time.Now()}
	b.take(list)
	if err := b.fill(); err != nil {
		if err == io.EOF {
			err = errPlaylist
		}
		return nil, err
	}
	header := http.Header{}
	header.Set("Content-Type", b.kind.ContentType())
	return &http.Response{Status: "200 OK", StatusCode: http.StatusOK, Header: header, Body: b}, nil
}

// fetchHLS reads the playlist that fetch asks for. base is its address after redirects.
func fetchHLS(fetch func() (*http.Response, error)) (text []byte, base *url.URL, err error) {
	resp, err := fetch()
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("playlist answered %s", resp.Status)
	}
	if len(resp.Request.URL.String()) > maxAddress {
		return nil, nil, errLongAddress
	}
	text, err = readPlaylist(resp, maxHLSPlaylist)
	if err != nil {
		return nil, nil, fmt.Errorf("read playlist: %w", err)
	}
	if !isHLS(text) || len(text) == maxHLSPlaylist {
		return nil, nil, errors.New("not a playlist of HLS, or one that is too long")
	}
	return text, resp.Request.URL, nil
}

// hlsBody is the joined audio of a playlist. It loads a segment when the radio has taken the one before, so a slow
// radio needs no more memory. It is read by one goroutine.
type hlsBody struct {
	ctx     context.Context // of the request of the radio
	client  *http.Client
	address string // the playlist

	queue  []hlsSegment // to be played
	next   int64        // the number of the first segment that is not in the queue yet
	taken  bool         // a playlist was taken, so next is set
	target time.Duration
	ended  bool

	loaded time.Time // when the playlist was asked for last
	news   bool      // it had new segments then
	idle   time.Time // since when it has none, zero if it has

	kind     music.Kind // of the stream, 0 before the first segment
	audio    []byte     // loaded, not read yet
	rest     []byte     // the start of a frame that goes on in the next segment
	failures int        // segments that failed one after another
}

// Close implements io.Closer. Nothing is open between two reads.
func (b *hlsBody) Close() error { return nil }

// Read implements io.Reader.
func (b *hlsBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(b.audio) == 0 {
		if err := b.fill(); err != nil {
			return 0, err
		}
	}
	n := copy(p, b.audio)
	b.audio = b.audio[n:]
	return n, nil
}

// fill loads the next segment with audio. It waits for a live stream to go on, but not before its first audio.
func (b *hlsBody) fill() error {
	var last error
	for {
		for len(b.queue) > 0 {
			seg := b.queue[0]
			b.queue = b.queue[1:]
			address, err := seg.address()
			seg.gap = seg.gap || err != nil
			if seg.cut || seg.gap {
				b.rest = nil
			}
			if seg.gap {
				continue
			}
			err = b.load(address)
			if err == nil {
				b.failures = 0
				return nil
			}
			b.rest, last = nil, err
			b.failures++
			if b.ctx.Err() != nil || b.failures == maxHLSFailures || b.kind == 0 && errors.Is(err, errHLSFormat) {
				return err
			}
		}
		switch {
		case b.kind == 0 && last != nil:
			return last
		case b.ended || b.kind == 0:
			return io.EOF
		}
		if err := b.reload(); err != nil {
			return err
		}
	}
}

// load reads the audio of the segment at address. A segment that cannot be loaded is tried a second time.
func (b *hlsBody) load(address string) error {
	data, kind, err := b.fetchSegment(address)
	if err != nil && !errors.Is(err, errHLSFormat) {
		if err := b.wait(hlsRetry); err != nil {
			return err
		}
		data, kind, err = b.fetchSegment(address)
	}
	if err != nil {
		return fmt.Errorf("segment: %w", err)
	}
	if b.kind != 0 && kind != b.kind {
		return fmt.Errorf("%w: a segment has another audio format", errHLSFormat)
	}
	frames, rest := music.WholeFrames(append(b.rest, data...), kind)
	if len(frames) == 0 {
		return fmt.Errorf("%w: a segment has no audio", errHLSFormat)
	}
	b.kind, b.audio, b.rest = kind, frames, bytes.Clone(rest)
	return nil
}

func (b *hlsBody) fetchSegment(address string) ([]byte, music.Kind, error) {
	ctx, cancel := context.WithTimeout(b.ctx, hlsSegmentTimeout)
	defer cancel()
	resp, err := outbound.Fetch(ctx, b.client, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("answered %s", resp.Status)
	}
	return segmentAudio(resp.Body)
}

// reload asks for the playlist again, when it is time for it, and takes its new segments. A playlist that cannot
// be loaded is like one without news. After hlsStall without news it returns an error.
func (b *hlsBody) reload() error {
	pause := b.target
	if !b.news {
		pause /= 2 // as the specification asks for
	}
	if err := b.wait(time.Until(b.loaded.Add(max(pause, hlsMinReload)))); err != nil {
		return err
	}
	b.loaded, b.news = time.Now(), false
	text, base, err := fetchHLS(func() (*http.Response, error) {
		return outbound.Fetch(b.ctx, b.client, http.MethodGet, b.address, nil)
	})
	if err == nil {
		var list hlsPlaylist
		if list, err = parseHLS(text, base); err == nil {
			b.take(list)
		}
	}
	switch {
	case b.news:
		b.idle = time.Time{}
	case b.idle.IsZero():
		b.idle = b.loaded
	case time.Since(b.idle) > max(hlsStall, 3*b.target):
		return errors.Join(errors.New("the live stream does not go on"), err)
	}
	return nil
}

// take adds the segments of list that are new to the queue. A live stream starts near its end.
func (b *hlsBody) take(list hlsPlaylist) {
	b.target, b.ended = list.target, list.ended
	if len(list.segments) == 0 {
		return
	}
	first, end := list.segments[0].number, list.segments[len(list.segments)-1].number+1
	// A playlist that is a bit older than the last one comes from another server of the network. One that is older
	// by more than its length has started to count again.
	restarted := b.taken && end < b.next-(end-first)
	if !b.taken || restarted {
		b.next = first
		if !list.ended {
			b.next = max(first, end-hlsLiveSegments)
		}
	}
	for _, seg := range list.segments {
		if seg.number < b.next {
			continue
		}
		seg.cut = seg.cut || seg.number > b.next || restarted // segments are missing before it
		restarted = false
		b.queue = append(b.queue, seg)
		b.next = seg.number + 1
		b.news = true
	}
	b.taken = true
}

// wait returns after d, or with an error when the radio has left.
func (b *hlsBody) wait(d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-b.ctx.Done():
		return b.ctx.Err()
	case <-timer.C:
		return b.ctx.Err()
	}
}
