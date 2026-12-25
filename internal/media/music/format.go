// Package music plays the audio files of a Nextcloud share as one live stream, as the legacy m3u.php did.
//
// The files of a station are shuffled into an order and joined into one byte stream: the radio gets
// the files one after another, as if it played one long file. This works for MP3 and for AAC in ADTS
// frames, because every frame starts with a sync word that a decoder finds on its own. So the stream
// is only rearranged, never decoded or encoded. Tags that a decoder would show as garbage (ID3, the
// Xing header frame) are overwritten with zeros, which keeps every byte offset of the stream exact.
//
// The package uses the standard library only, so it is part of the minimal build too.
package music

import (
	"path"
	"strings"
)

// Kind is the audio format of the files of one stream. A stream has one format, so a share with both
// MP3 and AAC files plays the format of most files.
type Kind int

const (
	// KindMP3 is MPEG-1/2/2.5 Audio Layer III (.mp3).
	KindMP3 Kind = iota + 1
	// KindAAC is AAC in ADTS frames (.aac).
	KindAAC
)

// ContentType is the Content-Type of a stream of this kind.
func (k Kind) ContentType() string {
	if k == KindAAC {
		return "audio/aac"
	}
	return "audio/mpeg"
}

// KindOf returns the format of a file by its name, and false for files that are not MP3 or AAC.
func KindOf(name string) (Kind, bool) {
	switch strings.ToLower(path.Ext(name)) {
	case ".mp3":
		return KindMP3, true
	case ".aac":
		return KindAAC, true
	}
	return 0, false
}

// id3Header is the size of an ID3v2 tag header; the payload follows it.
const id3Header = 10

// id3v2Size returns the size of the ID3v2 tag at the start of head, header and footer included, or 0
// if head does not start with a tag.
func id3v2Size(head []byte) int64 {
	if len(head) < id3Header || string(head[:3]) != "ID3" {
		return 0
	}
	// the size is a syncsafe integer: 7 bits per byte
	size := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
	total := id3Header + size
	if head[3] == 4 && head[5]&0x10 != 0 { // ID3v2.4 footer
		total += id3Header
	}
	return total
}

// mpegBitrates are the bitrates in kbit/s of Layer III by bitrate index, for MPEG-1 and for MPEG-2/2.5.
var (
	mpegBitrates1 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mpegBitrates2 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	// mpegRates are the sample rates by sample rate index, for MPEG-1, MPEG-2 and MPEG-2.5.
	mpegRates = map[byte][3]int{
		3: {44100, 48000, 32000}, // MPEG-1
		2: {22050, 24000, 16000}, // MPEG-2
		0: {11025, 12000, 8000},  // MPEG-2.5
	}
)

// mp3Frame is the parsed header of an MPEG Layer III frame.
type mp3Frame struct {
	length int  // frame length in bytes, header included
	mpeg1  bool // MPEG-1 (else MPEG-2 or 2.5)
	mono   bool // one channel
	crc    bool // a CRC word follows the header
}

// parseMP3 reads the header of an MPEG Layer III frame at the start of b. It returns false if b does
// not start with one.
func parseMP3(b []byte) (mp3Frame, bool) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 {
		return mp3Frame{}, false
	}
	version := (b[1] >> 3) & 3 // 3 MPEG-1, 2 MPEG-2, 0 MPEG-2.5, 1 reserved
	layer := (b[1] >> 1) & 3   // 1 is Layer III
	if version == 1 || layer != 1 {
		return mp3Frame{}, false
	}
	bitrateIndex, rateIndex := b[2]>>4, (b[2]>>2)&3
	if bitrateIndex == 0 || bitrateIndex == 15 || rateIndex == 3 {
		return mp3Frame{}, false // free format, bad bitrate or reserved sample rate
	}
	padding := int((b[2] >> 1) & 1)
	f := mp3Frame{
		mpeg1: version == 3,
		mono:  (b[3]>>6)&3 == 3,
		crc:   b[1]&1 == 0, // the protection bit is 0 when a CRC follows
	}
	rate := mpegRates[version][rateIndex]
	if f.mpeg1 {
		f.length = 144*mpegBitrates1[bitrateIndex]*1000/rate + padding
	} else {
		f.length = 72*mpegBitrates2[bitrateIndex]*1000/rate + padding
	}
	return f, f.length > 4
}

// xingFrame reports whether the MP3 frame b (parsed as f) is a VBR header frame, which carries "Xing"
// or "Info" after its side information, or "VBRI" at byte 36. Such a frame has no audio.
func xingFrame(b []byte, f mp3Frame) bool {
	side := 17 // MPEG-2/2.5 stereo
	switch {
	case f.mpeg1 && f.mono:
		side = 17
	case f.mpeg1:
		side = 32
	case f.mono:
		side = 9
	}
	off := 4 + side
	if f.crc {
		off += 2
	}
	if off+4 <= len(b) && (string(b[off:off+4]) == "Xing" || string(b[off:off+4]) == "Info") {
		return true
	}
	return len(b) >= 40 && string(b[36:40]) == "VBRI"
}

// parseADTS reads the header of an AAC ADTS frame at the start of b and returns the frame length,
// header included. It returns false if b does not start with one.
func parseADTS(b []byte) (int, bool) {
	if len(b) < 7 || b[0] != 0xff || b[1]&0xf6 != 0xf0 { // sync word, layer 00
		return 0, false
	}
	if (b[2]>>2)&0xf >= 13 { // sample rate index 13 to 15 are reserved
		return 0, false
	}
	length := int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5]>>5)
	return length, length >= 7
}

// span is a byte range [from, to) of a file.
type span struct {
	from, to int64
}

// headSize is how many bytes of a file are read to find its tags and its first frame.
const headSize = 16 << 10

// frameWindow is how far after the tags the first frame is searched for.
const frameWindow = 8 << 10

// analyze reads the layout of a file of the given kind from its first bytes head. It returns the byte
// ranges that the stream sends as zeros. The ID3v2 header is kept, so the first bytes of a stream still
// show a tag; its payload is zeroed. A Xing header frame is zeroed as a whole. ok is false if no frame
// of the kind is found where the audio starts; the file is then not played.
//
// A tag larger than head cannot be looked through, and a tag that ends near the end of head leaves too little of what
// follows it; the audio is then assumed to follow it.
func analyze(head []byte, size int64, kind Kind) (spans []span, ok bool) {
	var zero []span
	tag := id3v2Size(head)
	if tag > 0 {
		end := min(tag, size)
		if end > id3Header {
			zero = append(zero, span{id3Header, end})
		}
	}
	if tag >= int64(len(head)) {
		return zero, true
	}
	start := int(tag)
	for p := start; p < len(head) && p < start+frameWindow; p++ {
		switch kind {
		case KindAAC:
			if _, found := parseADTS(head[p:]); found {
				return zero, true
			}
		default:
			f, found := parseMP3(head[p:])
			if !found {
				continue
			}
			if xingFrame(head[p:], f) {
				zero = append(zero, span{int64(p), int64(p + f.length)})
			}
			return zero, true
		}
	}
	if len(head) == headSize && start+frameWindow > headSize {
		return zero, true
	}
	return nil, false
}
