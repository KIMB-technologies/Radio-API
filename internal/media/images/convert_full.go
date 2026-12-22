//go:build !minimal

package images

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	// The decoders of the formats a logo can have. Importing them registers them with image.Decode.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/tdewolff/canvas"
	"github.com/tdewolff/canvas/renderers/rasterizer"
	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// Available is true in the full build: logos are converted.
const Available = true

// Size is the side of the converted image, in pixels.
const Size = 256

// maxPixels limits the size of a decoded image, so a small file cannot take all memory when decoded: at most
// about 40 MB as RGBA (more for 16-bit formats).
const maxPixels = 10_000_000

// maxConverting is how many conversions run at the same time; others wait. With maxPixels it bounds the memory
// that logos take, whatever number of radios asks at once.
const maxConverting = 5

// converting holds one slot per running conversion.
var converting = make(chan struct{}, maxConverting)

// Convert returns raw, an image file of any supported format (sniffed, not trusted by its type), as a
// Size x Size PNG. The image is scaled to fit, keeping its aspect ratio, and centered on a white square,
// so the result is opaque. A file that is not an image is an error.
func Convert(raw []byte) (out []byte, err error) {
	converting <- struct{}{}
	defer func() { <-converting }()
	defer func() {
		// canvas parses untrusted SVG; a panic there must not stop the server
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("image: %v", r)
		}
	}()
	src, err := decode(raw)
	if err != nil {
		return nil, err
	}
	dst := fit(src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decode reads a raster image in any registered format, or an SVG.
func decode(raw []byte) (image.Image, error) {
	if isSVG(raw) {
		return renderSVG(raw)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("not an image: %w", err)
	}
	// int64: the product of two large sides overflows int on 32-bit platforms
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, errors.New("image dimensions not supported")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, err
}

// isSVG reports whether raw starts like an SVG document, after an optional XML declaration.
func isSVG(raw []byte) bool {
	head := raw
	if len(head) > 1024 {
		head = head[:1024]
	}
	return bytes.Contains(head, []byte("<svg"))
}

// renderSVG draws the SVG document at the size of its largest side in Size pixels.
func renderSVG(raw []byte) (image.Image, error) {
	c, err := canvas.ParseSVG(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("svg: %w", err)
	}
	w, h := c.Size()
	if !(w > 0 && h > 0) {
		return nil, errors.New("svg without size")
	}
	dpmm := float64(Size) / math.Max(w, h) // canvas units are millimeters
	return rasterizer.Draw(c, canvas.DPMM(dpmm), canvas.DefaultColorSpace), nil
}

// fit returns the Size x Size image: white, with src scaled to fit inside and centered.
func fit(src image.Image) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, Size, Size))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)

	b := src.Bounds()
	scale := math.Min(float64(Size)/float64(b.Dx()), float64(Size)/float64(b.Dy()))
	w := min(max(int(math.Round(float64(b.Dx())*scale)), 1), Size)
	h := min(max(int(math.Round(float64(b.Dy())*scale)), 1), Size)
	x := (Size - w) / 2
	y := (Size - h) / 2
	xdraw.CatmullRom.Scale(dst, image.Rect(x, y, x+w, y+h), src, b, xdraw.Over, nil)
	return dst
}
