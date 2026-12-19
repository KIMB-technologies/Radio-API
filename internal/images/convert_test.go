//go:build !minimal

package images

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"testing"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

// convertedPNG runs Convert and checks that the result is a Size x Size PNG without alpha.
func convertedPNG(t *testing.T, raw []byte) image.Image {
	t.Helper()
	out, err := Convert(raw)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	// IHDR: the color type is the byte after bit depth; 2 is RGB, 6 RGBA
	if len(out) < 26 || string(out[12:16]) != "IHDR" || out[25] != 2 {
		t.Errorf("PNG color type = %d, want 2 (RGB, no alpha)", out[25])
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("result is not a PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != Size || b.Dy() != Size {
		t.Fatalf("size = %v, want %dx%d", b, Size, Size)
	}
	return img
}

func encode(t *testing.T, img image.Image, f func(*bytes.Buffer, image.Image) error) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := f(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func solid(w, h int, c color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func TestConvertFormats(t *testing.T) {
	red := solid(40, 20, color.NRGBA{R: 200, A: 255})
	tests := map[string][]byte{
		"png": encode(t, red, func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }),
		"jpeg": encode(t, red, func(b *bytes.Buffer, i image.Image) error {
			return jpeg.Encode(b, i, &jpeg.Options{Quality: 90})
		}),
		"gif": encode(t, red, func(b *bytes.Buffer, i image.Image) error {
			return gif.Encode(b, i, nil)
		}),
		"bmp":  encode(t, red, func(b *bytes.Buffer, i image.Image) error { return bmp.Encode(b, i) }),
		"tiff": encode(t, red, func(b *bytes.Buffer, i image.Image) error { return tiff.Encode(b, i, nil) }),
	}
	webp, err := os.ReadFile("testdata/wide.webp")
	if err != nil {
		t.Fatal(err)
	}
	tests["webp"] = webp
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			convertedPNG(t, raw)
		})
	}
}

func TestConvertSVG(t *testing.T) {
	svg := []byte(`<?xml version="1.0"?>
<svg xmlns="http://www.w3.org/2000/svg" width="64" height="32" viewBox="0 0 64 32">
<rect x="0" y="0" width="32" height="32" fill="red"/></svg>`)
	img := convertedPNG(t, svg)
	// the drawing is 64x32 wide, so it covers the middle band and leaves white above and below
	if r, g, b, _ := img.At(20, 128).RGBA(); r < 0xf000 || g > 0x1000 || b > 0x1000 {
		t.Errorf("pixel inside the red square = %v, want red", img.At(20, 128))
	}
	if r, g, b, _ := img.At(20, 10).RGBA(); r < 0xf000 || g < 0xf000 || b < 0xf000 {
		t.Errorf("pixel above the drawing = %v, want white", img.At(20, 10))
	}
}

func TestConvertTransparentIsWhite(t *testing.T) {
	clear := solid(30, 30, color.NRGBA{}) // fully transparent
	img := convertedPNG(t, encode(t, clear, func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }))
	for _, p := range []image.Point{{0, 0}, {Size - 1, 0}, {0, Size - 1}, {Size - 1, Size - 1}, {Size / 2, Size / 2}} {
		if r, g, b, a := img.At(p.X, p.Y).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff || a != 0xffff {
			t.Errorf("pixel %v = %v, want opaque white", p, img.At(p.X, p.Y))
		}
	}
}

func TestConvertKeepsAspectRatio(t *testing.T) {
	// 40x20 is scaled to 256x128 and centered (rows 64 to 192): the bands above and below stay white
	img := convertedPNG(t, encode(t, solid(40, 20, color.NRGBA{B: 255, A: 255}),
		func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }))
	if r, g, b, _ := img.At(Size/2, Size/2).RGBA(); r > 0x1000 || g > 0x1000 || b < 0xe000 {
		t.Errorf("centre = %v, want blue", img.At(Size/2, Size/2))
	}
	if r, g, b, _ := img.At(Size/2, 8).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff {
		t.Errorf("band above the image = %v, want white", img.At(Size/2, 8))
	}
}

func TestConvertRejectsNonImages(t *testing.T) {
	for name, raw := range map[string][]byte{
		"text":             []byte("<html>not a logo</html>"),
		"empty":            {},
		"svg without size": []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`),
	} {
		if _, err := Convert(raw); err == nil {
			t.Errorf("%s: Convert succeeded", name)
		}
	}
}

// hugePNG is a PNG whose header claims a huge size; its data is never read.
func hugePNG() []byte {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	raw := buf.Bytes()
	// IHDR data starts at byte 16: width (4), height (4); fix the CRC over the changed data
	binary.BigEndian.PutUint32(raw[16:], 20000)
	binary.BigEndian.PutUint32(raw[20:], 20000)
	binary.BigEndian.PutUint32(raw[29:], crc32.ChecksumIEEE(raw[12:29]))
	return raw
}

func TestConvertRejectsHugeImages(t *testing.T) {
	if _, err := Convert(hugePNG()); err == nil {
		t.Error("an image of 400 megapixels was accepted")
	}
}
