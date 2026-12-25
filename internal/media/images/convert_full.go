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

	"github.com/tdewolff/canvas"
	"github.com/tdewolff/canvas/renderers/rasterizer"

	// The decoders of the formats a logo can have. Importing them registers them with image.Decode.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// Available is true in the full build: logos are converted.
const Available = true

// Size is the side of the converted image, in pixels.
const Size = 256

// maxPixels limits the size of a decoded image to about 40 MB as RGBA (more for 16-bit formats), so that a file that
// is too large is refused with a clear error, before the memory limit of the process ends its conversion.
const maxPixels = 10_000_000

// convert does the work of Convert, in the process that Convert starts.
func convert(raw []byte) (out []byte, err error) {
	defer func() { // the libraries parse an untrusted file
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	read := decode
	if isSVG(raw) {
		read = drawSVG
	}
	src, err := read(raw)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, fit(src)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decode reads a raster image in any registered format.
func decode(raw []byte) (image.Image, error) {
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
	return bytes.Contains(raw[:min(len(raw), 1024)], []byte("<svg"))
}

// drawSVG draws the SVG document raw, with Size pixels for its larger side.
func drawSVG(raw []byte) (image.Image, error) {
	c, err := canvas.ParseSVG(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	w, h := c.Size()
	if !(w > 0 && h > 0) {
		return nil, errors.New("svg without a size")
	}
	dpmm := float64(Size) / max(w, h) // canvas units are millimeters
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
