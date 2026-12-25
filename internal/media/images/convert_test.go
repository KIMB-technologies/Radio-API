//go:build !minimal

package images

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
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

// A logo that waits for its conversion has given back its fetch slot, so other fetches go on.
func TestConversionHoldsNoFetchSlot(t *testing.T) {
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	client := limit.NewFetches(1, 1, 2*time.Second).Client(outbound.NewClient(true))
	c, err := New(t.TempDir(), client, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	// all conversions are busy, as with files that hang
	for range maxConverting {
		c.conversions.places <- struct{}{}
	}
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

	for range maxConverting {
		<-c.conversions.places
	}
	if !<-loaded {
		t.Error("the logo was not loaded after the wait")
	}
}

// A request does not wait forever for a conversion that hangs. The next request for the same logo does not start
// it again, and its result is used when it ends after all.
func TestStuckConversion(t *testing.T) {
	c := newConversions()
	c.wait = 10 * time.Millisecond
	now := time.Unix(0, 0)
	c.now = func() time.Time { return now }

	release := make(chan struct{})
	defer close(release)
	hang := func() error { <-release; return nil }
	for i := range maxConverting {
		if err := c.check(); err != nil {
			t.Errorf("%d stuck: %v", i, err)
		}
		now = now.Add(stuckAfter)
		if err := c.run(string(rune('a'+i)), hang); !errors.Is(err, errNotConverted) {
			t.Fatalf("hanging conversion: err = %v, want errNotConverted", err)
		}
	}
	if err := c.check(); err != nil {
		t.Errorf("the last conversion is only busy: %v", err)
	}
	now = now.Add(stuckAfter)
	if c.check() == nil {
		t.Error("all conversions are stuck, but the check passes")
	}
	if err := c.run("more", func() error { t.Error("started without a place"); return nil }); !errors.Is(err, errNotConverted) {
		t.Errorf("no free place: err = %v, want errNotConverted", err)
	}

	release <- struct{}{} // one ends: its place is free again
	c.wait = 5 * time.Second
	if err := c.run("next", func() error { return nil }); err != nil {
		t.Errorf("free place: %v", err)
	}
	if c.check() != nil {
		t.Error("a place is free, but the check fails")
	}
}

// While a logo is converted for a request that gave up, the logo is neither fetched nor converted again.
func TestStuckLogoIsNotStartedTwice(t *testing.T) {
	var hits atomic.Int32
	srv := logoServer(t, &hits, 0)
	c, _ := newCache(t, time.Minute)
	c.conversions.wait = 10 * time.Millisecond
	url := srv.URL + "/logo.png"
	release, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		_ = c.conversions.run(url, func() error { <-release; return nil })
	}()
	for deadline := time.Now().Add(5 * time.Second); !c.conversions.isRunning(url) && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	<-ended // the request has given up, the conversion runs

	if _, ok := c.Get(context.Background(), url); ok || hits.Load() != 0 {
		t.Errorf("logo loaded = %v with %d downloads, want none", ok, hits.Load())
	}
	close(release)
	for deadline := time.Now().Add(5 * time.Second); c.conversions.isRunning(url) && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	c.conversions.wait = 5 * time.Second
	if _, ok := c.Get(context.Background(), url); !ok {
		t.Error("logo not loaded after its conversion ended")
	}
}
