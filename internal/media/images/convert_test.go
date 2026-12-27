//go:build !minimal

package images

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"

	"kimb-technologies.eu/radio-api/internal/utils/limit"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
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
	tests["ico with png"] = icoFile(tests["png"])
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

// hugePNG is a PNG whose header claims the size w x h; its data is never read.
func hugePNG(w, h uint32) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	raw := buf.Bytes()
	// IHDR data starts at byte 16: width (4), height (4); fix the CRC over the changed data
	binary.BigEndian.PutUint32(raw[16:], w)
	binary.BigEndian.PutUint32(raw[20:], h)
	binary.BigEndian.PutUint32(raw[29:], crc32.ChecksumIEEE(raw[12:29]))
	return raw
}

func TestConvertRejectsHugeImages(t *testing.T) {
	// 400 megapixels; just over the limit; and sides whose product overflows a 32-bit int
	for _, side := range [][2]uint32{{20000, 20000}, {3163, 3163}, {65536, 65537}} {
		if _, err := Convert(hugePNG(side[0], side[1])); err == nil {
			t.Errorf("an image of %d x %d was accepted", side[0], side[1])
		}
	}
}

// takePlaces takes every place for a conversion, and returns the function that gives them back.
func takePlaces() (release func()) {
	for range maxProcesses {
		places <- struct{}{}
	}
	return func() {
		for range maxProcesses {
			<-places
		}
	}
}

// A logo that waits for its conversion has given back its fetch slot, so other fetches go on.
func TestConversionHoldsNoFetchSlot(t *testing.T) {
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	client := limit.NewFetches(1, 1, 2*time.Second).Client(outbound.NewClient(true))
	c, err := New(t.TempDir(), client, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	release := takePlaces()
	loaded := make(chan bool, 1)
	go func() {
		_, ok := c.Get(context.Background(), srv.URL+"/logo.png")
		loaded <- ok
	}()
	for deadline := time.Now().Add(5 * time.Second); hits.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	resp, err := client.Get(srv.URL + "/logo.png")
	if err != nil {
		t.Errorf("fetch while a logo waits for its conversion: %v", err)
	} else {
		resp.Body.Close()
	}

	release()
	if !<-loaded {
		t.Error("the logo was not loaded after the wait")
	}
}

// A logo that finds no place for its conversion is not a broken logo: the next request loads it.
func TestNoPlaceIsNotAFailure(t *testing.T) {
	old := placeWait
	placeWait = 10 * time.Millisecond
	defer func() { placeWait = old }()
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	c, _ := newCache(t, time.Hour)

	release := takePlaces()
	if _, ok := c.Get(context.Background(), srv.URL+"/logo.png"); ok {
		t.Error("the logo was converted without a place")
	}
	release()
	if _, ok := c.Get(context.Background(), srv.URL+"/logo.png"); !ok {
		t.Error("the logo is taken as broken")
	}
}

// thinPNG is a PNG that is 1 pixel wide and h pixels high. It has few pixels, but scaling it takes 32 bytes for each
// of its rows several times over.
func thinPNG(h uint32) []byte {
	var data bytes.Buffer
	z := zlib.NewWriter(&data)
	io.CopyN(z, zeros{}, 2*int64(h)) // for each row the filter type and one gray pixel
	z.Close()

	out := []byte("\x89PNG\r\n\x1a\n")
	header := binary.BigEndian.AppendUint32([]byte{0, 0, 0, 1}, h)
	for _, chunk := range []struct {
		kind string
		data []byte
	}{{"IHDR", append(header, 8, 0, 0, 0, 0)}, {"IDAT", data.Bytes()}, {"IEND", nil}} {
		out = binary.BigEndian.AppendUint32(out, uint32(len(chunk.data)))
		sum := crc32.ChecksumIEEE(append([]byte(chunk.kind), chunk.data...))
		out = append(append(out, chunk.kind...), chunk.data...)
		out = binary.BigEndian.AppendUint32(out, sum)
	}
	return out
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// Small files that ask for endless memory, or for a stack that is too deep, end their own process only.
func TestConvertLimitsMemory(t *testing.T) {
	for name, raw := range map[string][]byte{
		"thin png":   thinPNG(maxPixels),
		"svg dashes": []byte(`<svg viewBox="0 0 100 100"><path d="M0 0 L100000000 0" stroke="black" stroke-dasharray="0.001 0.001"/></svg>`),
		// not larger: from about 1e15 on, the library counts the points as +Inf, which is no points at all on amd64
		"svg circle": []byte(`<svg viewBox="0 0 100 100"><circle r="1e13" stroke="red" stroke-width="3" fill="none"/></svg>`),
		"svg nested": []byte(`<svg viewBox="0 0 100 100">` + strings.Repeat("<g>", 1_600_000) + `</svg>`),
	} {
		_, err := Convert(raw)
		if err == nil || !strings.Contains(err.Error(), "memory") {
			t.Errorf("%s: err = %v, want the memory limit", name, err)
		}
	}
	// the next logo is converted
	convertedPNG(t, thinPNG(100))
}

// A conversion that takes too long is stopped, and its logo counts as broken.
func TestConvertLimitsTime(t *testing.T) {
	old := processTimeout
	processTimeout = time.Millisecond // less than the start of a process takes
	defer func() { processTimeout = old }()
	_, err := Convert(thinPNG(100))
	if err == nil || !strings.Contains(err.Error(), "longer than") || errors.Is(err, errNotConverted) {
		t.Errorf("err = %v, want the time limit", err)
	}
	if len(places) != 0 {
		t.Error("the stopped conversion keeps its place")
	}
}

// The largest images that are accepted stay below the memory limit.
func TestConvertLargestImages(t *testing.T) {
	// The race detector makes the conversion some 30 times slower, which is too long for the usual limit in the CI.
	old := processTimeout
	processTimeout = time.Minute
	defer func() { processTimeout = old }()
	const side = 3162 // squared, it is just below maxPixels
	convertedPNG(t, encode(t, image.NewNRGBA64(image.Rect(0, 0, side, side)), func(b *bytes.Buffer, i image.Image) error {
		return (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(b, i)
	}))
}
