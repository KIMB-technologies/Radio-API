package proxy

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"

	"kimb-technologies.eu/radio-api/internal/media/music"
)

const (
	// maxSegment is how much of one segment is read. One with video is larger than its audio.
	maxSegment = 32 << 20
	// maxSegmentAudio is how much audio one segment may have. It is kept in memory: 4 MiB are 100 s at 320 kbit/s.
	maxSegmentAudio = 4 << 20
	// tsPacket is the size of a packet of an MPEG transport stream, and tsSync its first byte.
	tsPacket = 188
	tsSync   = 0x47
)

var errSegmentSize = errors.New("a segment has too much audio")

// segmentAudio reads one segment of HLS and returns its audio as it is, in AAC (ADTS) or MP3 frames. The segment is
// the audio itself, after ID3 tags, or an MPEG transport stream. Any other format is errHLSFormat.
func segmentAudio(r io.Reader) ([]byte, music.Kind, error) {
	br := bufio.NewReader(io.LimitReader(r, maxSegment))
	head, err := br.Peek(tsPacket + 1)
	if err != nil && err != io.EOF {
		return nil, 0, err
	}
	if len(head) > tsPacket && head[0] == tsSync && head[tsPacket] == tsSync {
		return tsAudio(br)
	}

	data, err := io.ReadAll(io.LimitReader(br, maxSegmentAudio+1))
	if err != nil {
		return nil, 0, err
	}
	if len(data) > maxSegmentAudio {
		return nil, 0, errSegmentSize
	}
	data = music.SkipID3(data)
	aac, _ := music.WholeFrames(data, music.KindAAC)
	mp3, _ := music.WholeFrames(data, music.KindMP3)
	switch {
	case len(aac) == 0 && len(mp3) == 0:
		return nil, 0, fmt.Errorf("%w: a segment is not AAC, MP3 or MPEG-TS", errHLSFormat)
	case len(aac) >= len(mp3):
		return data, music.KindAAC, nil
	}
	return data, music.KindMP3, nil
}

// tsAudio returns the audio of the MPEG transport stream r: that of the first AAC or MP3 track of its first program.
// A stream that is cut off gives the audio up to there.
func tsAudio(r io.Reader) ([]byte, music.Kind, error) {
	var d tsDemuxer
	packet := make([]byte, tsPacket)
	for n := 0; ; n = 0 {
		for {
			_, err := io.ReadFull(r, packet[n:])
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				if len(d.audio) == 0 {
					return nil, 0, fmt.Errorf("%w: a segment has no AAC or MP3 track", errHLSFormat)
				}
				return d.audio, d.kind, nil
			}
			if err != nil {
				return nil, 0, err
			}
			if packet[0] == tsSync {
				break
			}
			// out of step: go on at the next byte that may start a packet
			if n = bytes.IndexByte(packet, tsSync); n < 0 {
				n = tsPacket
			}
			n = copy(packet, packet[n:])
		}
		d.add(packet)
		if len(d.audio) > maxSegmentAudio {
			return nil, 0, errSegmentSize
		}
	}
}

// tsDemuxer collects the audio of a transport stream. A PID names a track of the stream: PID 0 lists the programs
// (PAT), the PID of a program lists its tracks (PMT), and a track is cut into packets with a header (PES).
type tsDemuxer struct {
	pat, pmt tsSection
	pmtPID   int // 0 if not known yet
	audioPID int // 0 if not known yet
	kind     music.Kind
	counter  byte // the counter of the last audio packet
	inPES    bool // a PES packet has started
	audio    []byte
}

// add reads one packet of tsPacket bytes.
func (d *tsDemuxer) add(p []byte) {
	if p[1]&0x80 != 0 || p[3]&0xc0 != 0 || p[3]&0x10 == 0 { // broken, encrypted, or without content
		return
	}
	pid := int(p[1]&0x1f)<<8 | int(p[2])
	start := p[1]&0x40 != 0
	counter := p[3] & 0xf
	data := p[4:]
	if p[3]&0x20 != 0 { // an adaptation field comes first
		n := 1 + int(data[0])
		if n > len(data) {
			return
		}
		data = data[n:]
	}

	switch {
	case pid == 0:
		if s := d.pat.add(data, start); s != nil {
			d.readPAT(s)
		}
	case pid == d.pmtPID:
		if s := d.pmt.add(data, start); s != nil {
			d.readPMT(s)
		}
	case pid == d.audioPID:
		if d.inPES && counter == d.counter {
			return // a packet may be sent twice
		}
		d.counter = counter
		if start {
			d.inPES = false
			if len(data) < 9 || data[0] != 0 || data[1] != 0 || data[2] != 1 || 9+int(data[8]) > len(data) {
				return
			}
			d.inPES = true
			data = data[9+int(data[8]):]
		}
		if d.inPES {
			d.audio = append(d.audio, data...)
		}
	}
}

// readPAT takes the first program of the section s.
func (d *tsDemuxer) readPAT(s []byte) {
	if s[0] != 0 {
		return
	}
	for i := 8; i+4 <= len(s)-4; i += 4 { // a checksum of 4 bytes is at the end
		if program := int(s[i])<<8 | int(s[i+1]); program != 0 {
			d.pmtPID = int(s[i+2]&0x1f)<<8 | int(s[i+3])
			return
		}
	}
}

// readPMT takes the first track with AAC or MP3 of the section s.
func (d *tsDemuxer) readPMT(s []byte) {
	if s[0] != 2 || len(s) < 16 {
		return
	}
	for i := 12 + (int(s[10]&0xf)<<8 | int(s[11])); i+5 <= len(s)-4; i += 5 + (int(s[i+3]&0xf)<<8 | int(s[i+4])) {
		kind := music.Kind(0)
		switch s[i] {
		case 0x0f: // AAC in ADTS frames
			kind = music.KindAAC
		case 0x03, 0x04: // MPEG audio
			kind = music.KindMP3
		default:
			continue
		}
		pid := int(s[i+1]&0x1f)<<8 | int(s[i+2])
		if pid != d.audioPID && len(d.audio) > 0 {
			return // the track of a segment does not change
		}
		d.audioPID, d.kind = pid, kind
		return
	}
}

// tsSection joins the packets of a table. It holds at most 4 KiB, the largest section, and one packet.
type tsSection struct {
	data []byte
}

// add takes the content of a packet and returns the section when it is complete, else nil.
func (s *tsSection) add(data []byte, start bool) []byte {
	if start { // the first byte says where the section starts
		if len(data) == 0 || 1+int(data[0]) > len(data) {
			s.data = nil
			return nil
		}
		s.data = append([]byte(nil), data[1+int(data[0]):]...)
	} else if s.data != nil {
		s.data = append(s.data, data...)
	}
	if len(s.data) < 3 {
		return nil
	}
	n := 3 + (int(s.data[1]&0xf)<<8 | int(s.data[2]))
	if len(s.data) < n {
		return nil
	}
	section := s.data[:n]
	s.data = nil
	return section
}
