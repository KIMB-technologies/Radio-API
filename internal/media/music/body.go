package music

import (
	"context"
	"errors"
	"io"
	"log"
)

// errNoFile ends a stream when all files of its session are skipped (see maxFailures).
var errNoFile = errors.New("no file of the share can be played")

// Source opens the file at url at byte offset offset: the returned reader gives the file from that
// offset on. A failure is returned as an error and the file is then sent as zeros.
type Source func(ctx context.Context, url string, offset int64) (io.ReadCloser, error)

// tagLen is the size of an ID3v1 tag, which ends the file.
const tagLen = 128

// chunk is how many bytes are read from a file at once.
const chunk = 32 << 10

// Body returns the bytes [from, to) of the stream of s. The bytes are those of the files, with the
// tags and the Xing frame of each file replaced by zeros, so Body(from, to) is always the same bytes
// as the full stream from 0 to to, from position from on. A file that cannot be read, or that is not
// an audio file of the session's kind, is sent as zeros for its whole length, so the offsets after it
// do not move. A file that fails again and again is not asked for any more for a while (see maxFailures), and the
// stream ends with an error when this is so for all files. The caller closes the returned reader.
func Body(ctx context.Context, src Source, s *Session, from, to int64) io.ReadCloser {
	if to > s.total {
		to = s.total
	}
	return &reader{ctx: ctx, src: src, s: s, pos: from, to: to}
}

// reader joins the files of a session. It opens one file at a time, when the previous one ends.
type reader struct {
	ctx context.Context
	src Source
	s   *Session
	pos int64 // the offset in the stream of the next byte
	to  int64 // the offset in the stream where the reader ends
	cur *segment
}

// Read implements io.Reader.
func (r *reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if r.pos >= r.to {
			return 0, io.EOF
		}
		if r.cur == nil {
			if r.s.failures.skipAll(len(r.s.files)) {
				return 0, errNoFile
			}
			r.cur = r.open()
		}
		want := p
		if rest := r.to - r.pos; int64(len(want)) > rest {
			want = want[:rest]
		}
		n, err := r.cur.Read(want)
		r.pos += int64(n)
		if err == io.EOF {
			r.cur.Close()
			r.cur = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

// Close releases the file that is open, if any.
func (r *reader) Close() error {
	if r.cur != nil {
		r.cur.Close()
		r.cur = nil
	}
	return nil
}

// open returns the segment of the file that holds the byte at pos.
func (r *reader) open() *segment {
	i, off := r.s.locate(r.pos)
	f := r.s.files[i]
	seg := newSegment(f.Name, f.Size, off, r.s.Kind)
	if r.s.failures.skip(i) {
		seg.analysed = true // without a source, the segment is zeros
		return seg
	}
	readable := true
	if off > 0 {
		// the tags are at the start of the file, which is not sent: its layout comes from the head
		spans, ok := r.layoutOf(f, off)
		seg.setLayout(spans, ok)
		readable = ok
	} else {
		// a file that cannot be opened has no audio in its head either, so this counts both failures
		seg.analysedAs = func(ok bool) { r.count(i, ok) }
	}
	rc, err := r.src(r.ctx, f.URL, off)
	if err != nil {
		log.Printf("music: file %s of station %d: %v; sending zeros", f.Name, r.s.Key.Station, err)
		readable = false
	} else {
		seg.src = rc
	}
	if off > 0 {
		r.count(i, readable)
	}
	return seg
}

// count remembers whether file i could be played. A radio that hung up says nothing about the file.
func (r *reader) count(i int, ok bool) {
	if ok {
		r.s.failures.clear(i)
	} else if r.ctx.Err() == nil && r.s.failures.add(i) {
		log.Printf("music: file %s of station %d failed %d times; not asking for it for %s", r.s.files[i].Name, r.s.Key.Station, maxFailures, failPause)
	}
}

// segment is the rest of one file, from offset start to its end, as the stream sends it.
type segment struct {
	name  string
	kind  Kind
	size  int64         // the size of the file
	start int64         // the offset in the file of the first byte of the segment
	src   io.ReadCloser // nil: the bytes are zeros

	buf      []byte // read from src, not sent yet; buf[0] is at file offset emit
	emit     int64  // the file offset of the next byte to send
	have     int64  // the file offset up to which the bytes are in buf or sent
	srcDone  bool   // all bytes are in buf (or zeros)
	analysed bool   // the spans are known
	spans    []span // file ranges that are sent as zeros
	tail     bool   // the ID3v1 tag at the end of the file is looked at before it is sent

	analysedAs func(ok bool) // if set, analyse calls it with whether the file has audio of the kind
}

// newSegment returns the segment of the file name (of size size and kind kind) from offset start.
func newSegment(name string, size, start int64, kind Kind) *segment {
	return &segment{
		name:  name,
		kind:  kind,
		size:  size,
		start: start,
		emit:  start,
		have:  start,
		tail:  size >= tagLen && start <= size-tagLen,
	}
}

// Read sends the next bytes of the segment. It returns io.EOF at the end of the file.
func (g *segment) Read(p []byte) (int, error) {
	if !g.analysed {
		g.analyse()
	}
	if g.emit >= g.size {
		return 0, io.EOF
	}
	for {
		limit := g.size
		if g.tail && !g.srcDone {
			// the ID3v1 tag is only known once the end of the file is read: hold it back
			limit = g.size - tagLen
		}
		if avail := min(limit-g.emit, int64(len(g.buf))); avail > 0 {
			n := copy(p, g.buf[:avail])
			g.buf = g.buf[n:]
			g.zero(p[:n])
			g.emit += int64(n)
			return n, nil
		}
		if g.srcDone {
			// nothing left that may be sent: only possible for a held-back tail of a finished file
			return 0, io.EOF
		}
		g.fill()
	}
}

// zero replaces the bytes of p, which start at file offset emit, with zeros where the spans say so.
func (g *segment) zero(p []byte) {
	end := g.emit + int64(len(p))
	for _, sp := range g.spans {
		lo, hi := max(sp.from, g.emit), min(sp.to, end)
		if lo < hi {
			clear(p[lo-g.emit : hi-g.emit])
		}
	}
}

// layoutOf returns the layout of the file f for a segment that starts at off > 0, which does not send
// the start of the file. The head is read again, and the ID3v1 tag too if it begins before off: a
// segment that starts later holds it back only when it reads the whole tag. A file that cannot be read
// makes the file silence.
func (r *reader) layoutOf(f File, off int64) ([]span, bool) {
	head, ok := r.read(f, 0, min(headSize, f.Size))
	if !ok {
		return nil, false
	}
	spans, ok := analyze(head, f.Size, r.s.Kind)
	if ok && f.Size >= tagLen && off > f.Size-tagLen {
		if tail, got := r.read(f, f.Size-tagLen, tagLen); got && len(tail) >= 3 && string(tail[:3]) == "TAG" {
			spans = append(spans, span{f.Size - tagLen, f.Size})
		}
	}
	return spans, ok
}

// read returns up to n bytes of the file f from offset off. ok is false if the file cannot be read.
func (r *reader) read(f File, off, n int64) (b []byte, ok bool) {
	rc, err := r.src(r.ctx, f.URL, off)
	if err != nil {
		log.Printf("music: file %s of station %d: %v; sending zeros", f.Name, r.s.Key.Station, err)
		return nil, false
	}
	defer rc.Close()
	b = make([]byte, n)
	got, err := io.ReadFull(rc, b)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		log.Printf("music: file %s of station %d: %v; sending zeros", f.Name, r.s.Key.Station, err)
		return nil, false
	}
	return b[:got], true
}

// setLayout sets the byte ranges that are sent as zeros. ok is false if the file is not an audio file
// of the session's kind: then the whole file is sent as zeros.
func (g *segment) setLayout(spans []span, ok bool) {
	g.analysed = true
	if !ok {
		log.Printf("music: file %s is not an audio file of its kind; sending zeros", g.name)
		spans = []span{{0, g.size}}
	}
	// spans may already hold the ID3v1 range, found while the head was read
	g.spans = append(g.spans, spans...)
}

// analyse reads the layout of a segment that starts at the beginning of the file from its first bytes.
// A segment that starts later gets its layout from setLayout.
func (g *segment) analyse() {
	if g.start != 0 {
		g.analysed = true
		return
	}
	for g.have < min(headSize, g.size) && !g.srcDone {
		g.fill()
	}
	spans, ok := analyze(g.buf[:min(int64(len(g.buf)), headSize)], g.size, g.kind)
	g.setLayout(spans, ok)
	if g.analysedAs != nil {
		g.analysedAs(ok)
	}
}

// fill reads the next part of the file into buf. A file that ends early is filled with zeros, so its
// length stays right.
func (g *segment) fill() {
	if g.srcDone {
		return
	}
	n := min(g.size-g.have, chunk)
	if g.src == nil {
		g.buf = append(g.buf, make([]byte, n)...)
		g.have += n
	} else {
		data := make([]byte, n)
		read, err := io.ReadFull(g.src, data)
		g.buf = append(g.buf, data[:read]...)
		g.have += int64(read)
		if err != nil {
			if err != io.EOF && err != io.ErrUnexpectedEOF {
				log.Printf("music: file %s: %v; sending zeros for the rest", g.name, err)
			}
			// without a source the rest is zeros, made part by part: the rest may be as large as the stream
			g.Close()
			rest := n - int64(read)
			g.buf = append(g.buf, make([]byte, rest)...)
			g.have += rest
		}
	}
	if g.have >= g.size {
		g.srcDone = true
		g.Close()
		if g.tail {
			g.tail = false
			g.checkTail()
		}
	}
}

// checkTail looks at the last tagLen bytes of the file. An ID3v1 tag starts with "TAG"; it is sent as
// zeros. The bytes are in buf, since sending stops before them until the file is read to its end.
func (g *segment) checkTail() {
	at := g.size - tagLen - g.emit
	if at < 0 || at+tagLen > int64(len(g.buf)) {
		return
	}
	if string(g.buf[at:at+3]) == "TAG" {
		g.spans = append(g.spans, span{g.size - tagLen, g.size})
	}
}

// Close releases the source of the file. It is safe to call more than once.
func (g *segment) Close() {
	if g.src != nil {
		g.src.Close()
		g.src = nil
	}
}
