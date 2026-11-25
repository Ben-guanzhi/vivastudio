package main

// producticon_test.go — the generated icon must be a valid, non-blank RGBA
// square: a product icon that renders as empty pixels is worse than none.

import (
	"testing"
)

func TestProductIconShape(t *testing.T) {
	px := productIconRGBA()
	want := iconSize * iconSize * 4
	if len(px) != want {
		t.Fatalf("icon is %d bytes, want %d", len(px), want)
	}
	if got := productWindowIcon(); got.Size != iconSize || len(got.RGBA) != want {
		t.Fatalf("window icon = size %d, %d bytes", got.Size, len(got.RGBA))
	}
}

func TestProductIconIsNotBlank(t *testing.T) {
	px := productIconRGBA()
	colors := map[[4]byte]bool{}
	for i := 0; i < len(px); i += 4 {
		colors[[4]byte{px[i], px[i+1], px[i+2], px[i+3]}] = true
	}
	if len(colors) < 100 {
		t.Fatalf("the icon has only %d distinct colors — it is probably blank", len(colors))
	}
	// The caret is cyan: some pixels must be much greener than red.
	bright := 0
	for i := 0; i < len(px); i += 4 {
		if px[i+1] > 140 && px[i+1] > px[i]+60 {
			bright++
		}
	}
	if bright == 0 {
		t.Fatal("the cyan query caret never reached the pixels")
	}
}

func TestProductIconIsDeterministic(t *testing.T) {
	a, b := productIconRGBA(), productIconRGBA()
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("the icon changed between renders at byte %d", i)
		}
	}
}
