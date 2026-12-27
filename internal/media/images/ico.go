//go:build !minimal

package images

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
)

// An ICO file (favicon.ico) holds the same picture in several sizes, each as a PNG or as a BMP without its file
// header. The BMP has twice its height: a mask of transparent pixels follows the colors.

func init() {
	image.RegisterFormat("ico", "\x00\x00\x01\x00", decodeICO, decodeICOConfig)
}

var errICO = errors.New("not a valid ICO file")

const (
	icoHeader = 6
	icoEntry  = 16
	dibHeader = 40
)

// largestIcon returns the data of the largest picture of the ICO file raw, of those the one with the most colors.
func largestIcon(raw []byte) ([]byte, error) {
	if len(raw) < icoHeader {
		return nil, errICO
	}
	var best []byte
	var bestSize, bestBits int
	for i := range int(binary.LittleEndian.Uint16(raw[4:])) {
		at := icoHeader + i*icoEntry
		if at+icoEntry > len(raw) {
			break
		}
		e := raw[at : at+icoEntry]
		side := func(b byte) int { // 0 stands for 256
			if b == 0 {
				return 256
			}
			return int(b)
		}
		size, bits := side(e[0])*side(e[1]), int(binary.LittleEndian.Uint16(e[6:]))
		length, offset := int64(binary.LittleEndian.Uint32(e[8:])), int64(binary.LittleEndian.Uint32(e[12:]))
		if offset+length > int64(len(raw)) || length < dibHeader {
			continue
		}
		if size > bestSize || size == bestSize && bits > bestBits {
			best, bestSize, bestBits = raw[offset:offset+length], size, bits
		}
	}
	if best == nil {
		return nil, errICO
	}
	return best, nil
}

func isPNG(data []byte) bool { return bytes.HasPrefix(data, []byte("\x89PNG")) }

func decodeICOConfig(r io.Reader) (image.Config, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return image.Config{}, err
	}
	data, err := largestIcon(raw)
	if err != nil {
		return image.Config{}, err
	}
	if isPNG(data) {
		return png.DecodeConfig(bytes.NewReader(data))
	}
	d, err := parseDIB(data)
	return image.Config{ColorModel: color.NRGBAModel, Width: d.width, Height: d.height}, err
}

func decodeICO(r io.Reader) (image.Image, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	data, err := largestIcon(raw)
	if err != nil {
		return nil, err
	}
	if isPNG(data) {
		return png.Decode(bytes.NewReader(data))
	}
	d, err := parseDIB(data)
	if err != nil {
		return nil, err
	}
	return d.image(), nil
}

// dib is a BMP of an ICO file. The rows of colors and mask go from the bottom to the top.
type dib struct {
	width, height, bits int
	palette             []byte // 4 bytes per color: blue, green, red, 0
	colors, mask        []byte
	colorRow, maskRow   int // the bytes of a row
}

// parseDIB reads the header of the BMP data and checks that all its pixels are there.
func parseDIB(data []byte) (dib, error) {
	if len(data) < dibHeader {
		return dib{}, errICO
	}
	header := int64(binary.LittleEndian.Uint32(data))
	width := int64(int32(binary.LittleEndian.Uint32(data[4:])))
	height := int64(int32(binary.LittleEndian.Uint32(data[8:]))) / 2
	bits := int64(binary.LittleEndian.Uint16(data[14:]))
	compression := binary.LittleEndian.Uint32(data[16:])
	used := int64(binary.LittleEndian.Uint32(data[32:]))
	if header < dibHeader || header > int64(len(data)) || compression != 0 ||
		width <= 0 || height <= 0 || width > 1024 || height > 1024 {
		return dib{}, errICO
	}
	switch bits {
	case 1, 4, 8:
		if used == 0 || used > 1<<bits {
			used = 1 << bits
		}
	case 24, 32:
		used = 0 // no palette
	default:
		return dib{}, errICO
	}

	d := dib{width: int(width), height: int(height), bits: int(bits)}
	d.colorRow = (d.width*d.bits + 31) / 32 * 4
	d.maskRow = (d.width + 31) / 32 * 4
	rest := data[header:]
	if len(rest) < int(used)*4+d.colorRow*d.height {
		return dib{}, errICO
	}
	d.palette, rest = rest[:used*4], rest[used*4:]
	d.colors, rest = rest[:d.colorRow*d.height], rest[d.colorRow*d.height:]
	if len(rest) >= d.maskRow*d.height { // some files have none
		d.mask = rest[:d.maskRow*d.height]
	}
	return d, nil
}

// image draws the pixels. With 32 bits, a pixel has its own alpha, and the mask counts only if all of them are 0,
// as in files of programs that do not know the alpha.
func (d dib) image() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, d.width, d.height))
	hasAlpha := false
	for y := range d.height {
		row := d.colors[(d.height-1-y)*d.colorRow:]
		for x := range d.width {
			c := color.NRGBA{A: 0xff}
			switch d.bits {
			case 32:
				c = color.NRGBA{R: row[x*4+2], G: row[x*4+1], B: row[x*4], A: row[x*4+3]}
				hasAlpha = hasAlpha || c.A != 0
			case 24:
				c.R, c.G, c.B = row[x*3+2], row[x*3+1], row[x*3]
			default:
				bit := x * d.bits
				i := int(row[bit/8]>>(8-d.bits-bit%8)) & (1<<d.bits - 1) * 4
				if i+4 <= len(d.palette) {
					c.R, c.G, c.B = d.palette[i+2], d.palette[i+1], d.palette[i]
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	if hasAlpha {
		return img
	}
	for y := range d.height {
		for x := range d.width {
			alpha := byte(0xff)
			if d.mask != nil && d.mask[(d.height-1-y)*d.maskRow+x/8]&(0x80>>(x%8)) != 0 {
				alpha = 0
			}
			img.Pix[img.PixOffset(x, y)+3] = alpha
		}
	}
	return img
}
