package music

import (
	"bytes"
	"testing"
)

// adtsFrame returns an ADTS frame of n bytes filled with fill.
func adtsFrame(n int, fill byte) []byte {
	f := bytes.Repeat([]byte{fill}, n)
	copy(f, []byte{0xff, 0xf1, 0x5c, 0x40 | byte(n>>11), byte(n >> 3), byte(n<<5) | 0x1f, 0xfc})
	return f
}

func TestWholeFrames(t *testing.T) {
	a, b, c := adtsFrame(100, 1), adtsFrame(200, 2), adtsFrame(50, 3)
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	for _, tc := range []struct {
		name               string
		in, frames, remain []byte
	}{
		{"whole", join(a, b, c), join(a, b, c), nil},
		{"one", a, a, nil},
		{"garbage before and between", join([]byte("xx\xff\xf1"), a, b, []byte("yy"), b, c), join(a, b, b, c), nil},
		{"cut in a frame", join(a, b, c[:20]), join(a, b), c[:20]},
		{"cut in a header", join(a, b, c[:3]), join(a, b), c[:3]},
		{"starts in a frame", join(a[40:], b, c), join(b, c), nil},
		{"nothing", []byte("no audio at all"), nil, nil},
		{"empty", nil, nil, nil},
	} {
		frames, rest := WholeFrames(tc.in, KindAAC)
		if !bytes.Equal(frames, tc.frames) || !bytes.Equal(rest, tc.remain) {
			t.Errorf("%s: %d bytes and %d left, want %d and %d", tc.name, len(frames), len(rest), len(tc.frames), len(tc.remain))
		}
	}
	mp3 := make([]byte, 417) // MPEG-1 Layer III, 128 kbit/s, 44.1 kHz
	copy(mp3, []byte{0xff, 0xfb, 0x90, 0})
	if frames, rest := WholeFrames(join(mp3, mp3, mp3[:9]), KindMP3); len(frames) != 834 || len(rest) != 9 {
		t.Errorf("MP3: %d bytes and %d left", len(frames), len(rest))
	}
	if frames, _ := WholeFrames(join(mp3, mp3), KindAAC); frames != nil {
		t.Error("MP3 is taken for AAC")
	}
}

func TestSkipID3(t *testing.T) {
	tag := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x05"), "hello"...)
	if got := SkipID3(append(append(bytes.Clone(tag), tag...), "audio"...)); string(got) != "audio" {
		t.Errorf("got %q", got)
	}
	if got := SkipID3([]byte("ID3\x04\x00\x00\x7f\x7f\x7f\x7fabc")); got != nil {
		t.Errorf("a tag longer than the data gives %q", got)
	}
}
