package main

// blobimage_test.go — BLOB image rendering. The decode is strict: only a
// recognisable PNG/JPEG reaches the bitmap control, so a random BLOB keeps its
// hex/text view instead of failing later in a renderer.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestBlobBitmapDecodesPNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 1, color.RGBA{G: 255, A: 128})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode: %v", err)
	}
	bmp, ok := blobBitmap(buf.Bytes())
	if !ok {
		t.Fatal("a valid PNG was refused")
	}
	if bmp.Width != 3 || bmp.Height != 2 || len(bmp.Pix) != 3*2*4 {
		t.Fatalf("bitmap = %dx%d, %d bytes", bmp.Width, bmp.Height, len(bmp.Pix))
	}
	if bmp.Stride != 3*4 {
		t.Fatalf("stride = %d", bmp.Stride)
	}
	// Opaque red is BGRA = 0,0,255,255 at pixel (0,0).
	px := bmp.Pix[0:4]
	if px[0] != 0 || px[1] != 0 || px[2] != 255 || px[3] != 255 {
		t.Fatalf("red pixel = %v", px)
	}
	// A half-transparent green: premultiplied by 128/255.
	gp := bmp.Pix[(1*3+1)*4 : (1*3+1)*4+4]
	if gp[1] == 0 || gp[2] != 0 || gp[3] != 128 {
		t.Fatalf("green pixel = %v", gp)
	}
}

func TestBlobBitmapRefusesNonImages(t *testing.T) {
	for _, data := range [][]byte{
		nil,
		{0x00, 0x01, 0x02},
		[]byte("not an image at all, just text"),
		// A PNG magic prefix with garbage after it must fail at decode.
		append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("garbage")...),
	} {
		if _, ok := blobBitmap(data); ok {
			t.Errorf("non-image bytes were accepted: %q", data)
		}
	}
}
