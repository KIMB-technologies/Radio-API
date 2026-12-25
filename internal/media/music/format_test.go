package music

import (
	"bytes"
	"testing"
)

// testMP3Frame returns a frame header of MPEG-1 Layer III, 128 kbit/s, 44.1 kHz, stereo, without CRC, and
// the rest of its frame of 417 bytes.
func testMP3Frame() []byte {
	b := make([]byte, 417)
	copy(b, []byte{0xff, 0xfb, 0x90, 0x00})
	for i := 4; i < len(b); i++ {
		b[i] = 0xaa
	}
	return b
}

// xingFrameBytes returns a VBR header frame: the frame of mp3Frame with "Xing" after the side information.
func xingFrameBytes() []byte {
	b := testMP3Frame()
	copy(b[36:], "Xing")
	return b
}

func TestID3v2Size(t *testing.T) {
	// syncsafe 256 in bytes 6 to 9: 10 + 256
	head := []byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0x02, 0x00}
	if got := id3v2Size(head); got != 266 {
		t.Errorf("size = %d, want 266", got)
	}
	// ID3v2.4 with a footer flag adds the footer
	head = []byte{'I', 'D', '3', 4, 0, 0x10, 0, 0, 0x02, 0x00}
	if got := id3v2Size(head); got != 276 {
		t.Errorf("v2.4 with footer: size = %d, want 276", got)
	}
	if got := id3v2Size([]byte("RIFF....")); got != 0 {
		t.Errorf("no tag: size = %d, want 0", got)
	}
}

func TestParseMP3(t *testing.T) {
	f, ok := parseMP3(testMP3Frame())
	if !ok || f.length != 417 || !f.mpeg1 || f.mono || f.crc {
		t.Fatalf("MPEG-1 128 kbit/s 44.1 kHz: got %+v, %v", f, ok)
	}
	// MPEG-2 Layer III, 64 kbit/s, 22.05 kHz, mono: 72 * 64000 / 22050 = 208 bytes
	mpeg2 := []byte{0xff, 0xf3, 0x80, 0xc0}
	f, ok = parseMP3(mpeg2)
	if !ok || f.length != 208 || f.mpeg1 || !f.mono {
		t.Fatalf("MPEG-2 64 kbit/s 22.05 kHz mono: got %+v, %v", f, ok)
	}
	// Layer II (0xFD has layer bits 10) is not MP3
	if _, ok := parseMP3([]byte{0xff, 0xfd, 0x90, 0x00}); ok {
		t.Error("Layer II frame accepted as MP3")
	}
	// free format (bitrate index 0) and reserved sample rate are refused
	if _, ok := parseMP3([]byte{0xff, 0xfb, 0x00, 0x00}); ok {
		t.Error("free format accepted")
	}
	if _, ok := parseMP3([]byte{0xff, 0xfb, 0x9c, 0x00}); ok {
		t.Error("reserved sample rate accepted")
	}
	if _, ok := parseMP3([]byte{0x00, 0x00, 0x00, 0x00}); ok {
		t.Error("no sync word accepted")
	}
}

func TestXingFrame(t *testing.T) {
	f, _ := parseMP3(xingFrameBytes())
	if !xingFrame(xingFrameBytes(), f) {
		t.Error("Xing frame not found")
	}
	if xingFrame(testMP3Frame(), f) {
		t.Error("audio frame taken for a Xing frame")
	}
	// the same for a mono MPEG-2 frame, whose side information is 9 bytes: "Info" at 4+9
	mono := []byte{0xff, 0xf3, 0x80, 0xc0}
	mono = append(mono, make([]byte, 200)...)
	copy(mono[13:], "Info")
	fm, _ := parseMP3(mono)
	if !xingFrame(mono, fm) {
		t.Error("Info frame of a mono MPEG-2 file not found")
	}
}

func TestParseADTS(t *testing.T) {
	// MPEG-4 ADTS, 44.1 kHz, frame length 100 bytes
	h := []byte{0xff, 0xf1, 0x50, 0x40, 12, 0x80, 0, 0}
	n, ok := parseADTS(h)
	if !ok || n != 100 {
		t.Fatalf("ADTS length = %d, %v; want 100", n, ok)
	}
	if _, ok := parseADTS([]byte{0xff, 0xf3, 0x50, 0x40, 12, 0x80, 0}); ok {
		t.Error("Layer bits 01 accepted as ADTS")
	}
}

func TestKindOf(t *testing.T) {
	for name, want := range map[string]Kind{"a.mp3": KindMP3, "A.MP3": KindMP3, "x/b.aac": KindAAC, "c.ogg": 0, "d": 0} {
		got, ok := KindOf(name)
		if want == 0 && ok || want != 0 && (!ok || got != want) {
			t.Errorf("KindOf(%q) = %v, %v; want %v", name, got, ok, want)
		}
	}
}

func TestAnalyze(t *testing.T) {
	// a tag of 20 bytes, then a Xing frame: the payload and the Xing frame are zeros, the header is kept
	head := append([]byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, 10}, bytes.Repeat([]byte{0x55}, 10)...)
	head = append(head, xingFrameBytes()...)
	spans, ok := analyze(head, 1000, KindMP3)
	if !ok {
		t.Fatal("tagged MP3 rejected")
	}
	want := []span{{10, 20}, {20, 437}}
	if len(spans) != len(want) || spans[0] != want[0] || spans[1] != want[1] {
		t.Errorf("spans = %v, want %v", spans, want)
	}

	// a plain frame after a tag is not zeroed
	plain := append([]byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, 0}, testMP3Frame()...)
	spans, ok = analyze(plain, 1000, KindMP3)
	if !ok || len(spans) != 0 {
		t.Errorf("plain frame: spans = %v, ok = %v", spans, ok)
	}

	// text is not audio
	if _, ok := analyze(bytes.Repeat([]byte("text "), 100), 500, KindMP3); ok {
		t.Error("text accepted as MP3")
	}
	// an ADTS frame is no MP3 frame
	adts := []byte{0xff, 0xf1, 0x50, 0x40, 12, 0x80, 0, 0}
	if _, ok := analyze(append(adts, make([]byte, 100)...), 500, KindMP3); ok {
		t.Error("ADTS accepted as MP3")
	}
	if _, ok := analyze(append(adts, make([]byte, 100)...), 500, KindAAC); !ok {
		t.Error("ADTS rejected as AAC")
	}
}

// A tag that ends near the end of the head leaves too little to find the first frame, but the file has audio.
func TestAnalyzeTagAtTheEndOfTheHead(t *testing.T) {
	for _, tag := range []int{headSize - 5000, headSize - 4, headSize - 3, headSize - 1, headSize, headSize + 1} {
		head := make([]byte, headSize)
		n := tag - id3Header
		copy(head, []byte{'I', 'D', '3', 3, 0, 0, byte(n>>21) & 0x7f, byte(n>>14) & 0x7f, byte(n>>7) & 0x7f, byte(n) & 0x7f})
		if spans, ok := analyze(head, 1<<20, KindMP3); !ok || len(spans) != 1 || spans[0] != (span{id3Header, int64(tag)}) {
			t.Errorf("tag of %d bytes: %v, %v", tag, spans, ok)
		}
	}
	if _, ok := analyze(make([]byte, headSize), 1<<20, KindMP3); ok {
		t.Error("a file without a tag and a frame is accepted")
	}
}
