package music

// frameHeader is how many bytes frameLength needs at most.
const frameHeader = 7

// frameLength returns the length of the audio frame of the given kind at the start of b, or 0 if b does not start
// with one.
func frameLength(b []byte, kind Kind) int {
	if kind == KindAAC {
		n, _ := parseADTS(b)
		return n
	}
	if f, ok := parseMP3(b); ok {
		return f.length
	}
	return 0
}

// WholeFrames returns the audio frames of the given kind in b, without the bytes between them (such as tags). A
// frame counts if it follows another one, or if another one or the end of b follows it, since the sync word alone
// may be in any data. rest is the start of a last frame that goes on after b.
func WholeFrames(b []byte, kind Kind) (frames, rest []byte) {
	follows := false // the frame before ends at p
	for p := 0; p < len(b); {
		n := frameLength(b[p:], kind)
		end := p + n
		switch {
		case n == 0 && follows && len(b)-p < frameHeader:
			return frames, b[p:]
		case n > 0 && follows && end > len(b):
			return frames, b[p:]
		case n > 0 && (follows || end == len(b) || end < len(b) && frameLength(b[end:], kind) > 0):
			frames = append(frames, b[p:end]...)
			p, follows = end, true
		default:
			p, follows = p+1, false
		}
	}
	return frames, nil
}

// SkipID3 returns b without the ID3v2 tags at its start.
func SkipID3(b []byte) []byte {
	for {
		size := id3v2Size(b)
		if size == 0 {
			return b
		}
		if size > int64(len(b)) {
			return nil
		}
		b = b[size:]
	}
}
