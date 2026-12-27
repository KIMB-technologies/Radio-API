//go:build !minimal

package images

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"testing"
)

// icoFile returns an ICO file with the pictures, the first one the smallest.
func icoFile(pictures ...[]byte) []byte {
	out := []byte{0, 0, 1, 0, byte(len(pictures)), 0}
	offset := icoHeader + len(pictures)*icoEntry
	for i, p := range pictures {
		e := make([]byte, icoEntry)
		e[0], e[1] = byte(16*(i+1)), byte(16*(i+1))
		binary.LittleEndian.PutUint32(e[8:], uint32(len(p)))
		binary.LittleEndian.PutUint32(e[12:], uint32(offset))
		out = append(out, e...)
		offset += len(p)
	}
	return append(out, bytes.Join(pictures, nil)...)
}

// dibData returns the BMP of an ICO file: the header, then the palette, colors and mask in rest.
func dibData(width, height, bits int, rest ...byte) []byte {
	h := make([]byte, dibHeader)
	binary.LittleEndian.PutUint32(h, dibHeader)
	binary.LittleEndian.PutUint32(h[4:], uint32(int32(width)))
	binary.LittleEndian.PutUint32(h[8:], uint32(int32(2*height)))
	binary.LittleEndian.PutUint16(h[12:], 1)
	binary.LittleEndian.PutUint16(h[14:], uint16(bits))
	return append(h, rest...)
}

// TestDecodeICO decodes pictures of 2x2 pixels: red and green above, blue and a transparent one below.
func TestDecodeICO(t *testing.T) {
	red, green, blue := color.NRGBA{R: 255, A: 255}, color.NRGBA{G: 255, A: 255}, color.NRGBA{B: 255, A: 255}
	mask := []byte{0x40, 0, 0, 0, 0, 0, 0, 0} // rows from the bottom to the top
	palette := []byte{255, 0, 0, 0 /**/, 0, 0, 255, 0 /**/, 0, 255, 0, 0 /**/, 0, 0, 0, 0}
	full := append(bytes.Clone(palette), make([]byte, 4*12)...) // the 16 colors of 4 bits
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	for name, data := range map[string][]byte{
		"32 bits":               dibData(2, 2, 32, join([]byte{255, 0, 0, 255 /**/, 0, 0, 0, 0 /**/, 0, 0, 255, 255 /**/, 0, 255, 0, 255}, make([]byte, 8))...),
		"32 bits without alpha": dibData(2, 2, 32, join([]byte{255, 0, 0, 0 /**/, 0, 0, 0, 0 /**/, 0, 0, 255, 0 /**/, 0, 255, 0, 0}, mask)...),
		"24 bits":               dibData(2, 2, 24, join([]byte{255, 0, 0, 0, 0, 0, 0, 0 /**/, 0, 0, 255, 0, 255, 0, 0, 0}, mask)...),
		"8 bits":                dibData(2, 2, 8, join(palette, make([]byte, 4*252), []byte{0, 3, 0, 0 /**/, 1, 2, 0, 0}, mask)...),
		"4 bits":                dibData(2, 2, 4, join(full, []byte{0x03, 0, 0, 0 /**/, 0x12, 0, 0, 0}, mask)...),
	} {
		img, err := decode(icoFile(dibData(1, 1, 24, make([]byte, 8)...), data)) // the larger one is taken
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if b := img.Bounds(); b.Dx() != 2 || b.Dy() != 2 {
			t.Errorf("%s: size %v", name, b)
			continue
		}
		_, _, _, alpha := img.At(1, 1).RGBA()
		if img.At(0, 0) != red || img.At(1, 0) != green || img.At(0, 1) != blue || alpha != 0 {
			t.Errorf("%s: %v %v %v %v", name, img.At(0, 0), img.At(1, 0), img.At(0, 1), img.At(1, 1))
		}
	}
	one := dibData(1, 1, 1, 255, 255, 255, 0, 0, 0, 255, 0, 0x80, 0, 0, 0, 0, 0, 0, 0)
	if img, err := decode(icoFile(one)); err != nil || img.At(0, 0) != red {
		t.Errorf("1 bit: %v", err)
	}
}

func TestBrokenICO(t *testing.T) {
	good := icoFile(dibData(2, 2, 32, make([]byte, 24)...))
	for n := range len(good) - 8 { // the mask may be missing
		if _, err := decode(good[:n]); err == nil {
			t.Errorf("the first %d bytes are accepted", n)
		}
	}
	for name, data := range map[string][]byte{
		"huge":       dibData(1<<30, 1<<30, 32),
		"negative":   dibData(-2, -2, 32, make([]byte, 24)...),
		"no size":    dibData(0, 0, 32),
		"16 bits":    dibData(1, 1, 16, make([]byte, 8)...),
		"no palette": dibData(1, 1, 8, make([]byte, 8)...),
	} {
		if _, err := decode(icoFile(data)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
