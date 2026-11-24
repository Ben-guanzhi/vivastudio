package main

// blobimage.go — rendering an image BLOB in the cell viewer.
//
// The framework already has a bitmap control (ui.Image over gfx.Bitmap): the
// earlier "PNG blocked" note in the gap doc was about EXPORTING the ER diagram
// (there is no pixel read-back from a canvas), not about DISPLAYING an image.
// A stored picture only needs decoding into the premultiplied BGRA pixels the
// framework expects, which the standard library can do.
//
// The decode is deliberately strict about what counts as an image: a BLOB of
// arbitrary bytes must not be offered as a picture just because it decoded
// into something. Only PNG and JPEG are recognised, by both content and the
// decoder actually succeeding.

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"

	"github.com/vivaui/viva/gfx"
)

// blobBitmap decodes a BLOB into a gfx.Bitmap. It returns false when the bytes
// are not a supported image, so the caller can keep the hex/text view for a
// generic BLOB.
func blobBitmap(data []byte) (gfx.Bitmap, bool) {
	if len(data) < 8 {
		return gfx.Bitmap{}, false
	}
	// Sniff the magic bytes first: a driver that stored compressed text must
	// not be pushed through an image decoder on the strength of a lucky decode.
	png := bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	jpg := data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	if !png && !jpg {
		return gfx.Bitmap{}, false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, false
	}
	return bitmapOf(img), true
}

// bitmapOf converts a Go image into premultiplied BGRA, row-major, top row
// first — the format gfx.Bitmap documents.
func bitmapOf(img image.Image) gfx.Bitmap {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return gfx.Bitmap{}
	}
	// Draw into an NRGBA image so the colour values are already premultiplied
	// by the time we read them.
	rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := rgba.NRGBAAt(x, y)
			a := uint32(c.A)
			// Premultiply: the framework stores premultiplied BGRA.
			r := uint32(c.R) * a / 255
			g := uint32(c.G) * a / 255
			bl := uint32(c.B) * a / 255
			i := (y*w + x) * 4
			pix[i] = byte(bl)
			pix[i+1] = byte(g)
			pix[i+2] = byte(r)
			pix[i+3] = byte(a)
		}
	}
	return gfx.Bitmap{Pix: pix, Width: w, Height: h, Stride: w * 4}
}
