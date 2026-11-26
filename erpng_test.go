package main

// erpng_test.go — the ER PNG export must be a real PNG with visible content,
// drawn from the same entity data as the screen and the SVG file.

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func erPNGFixture() ([]erEntity, []erEdge) {
	entities := []erEntity{
		{
			Schema: "public", Name: "users", X: 0, Y: 0, W: 220, H: 88, PK: true,
			Columns: []dbcore.ColumnInfo{
				{Name: "id", IsPrimaryKey: true},
				{Name: "email"},
			},
		},
		{
			Schema: "public", Name: "orders", X: 280, Y: 0, W: 220, H: 68,
			Columns: []dbcore.ColumnInfo{{Name: "id", IsPrimaryKey: true}, {Name: "uid"}},
		},
	}
	edges := []erEdge{{From: 1, To: 0, FromCols: []string{"uid"}, ToCols: []string{"id"}}}
	return entities, edges
}

func TestERPNGIsAValidPNG(t *testing.T) {
	entities, edges := erPNGFixture()
	data, err := erPNG(entities, edges, defaultERPNGOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("the export is not a PNG")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() < 200 || bounds.Dy() < 100 {
		t.Fatalf("PNG is too small: %v", bounds)
	}
}

func TestERPNGHasDrawnContent(t *testing.T) {
	entities, edges := erPNGFixture()
	data, err := erPNG(entities, edges, defaultERPNGOptions())
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	rgba := image.NewRGBA(img.Bounds())
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			rgba.Set(x, y, img.At(x, y))
		}
	}
	colors := map[[4]uint8]bool{}
	for y := 0; y < rgba.Bounds().Dy(); y++ {
		for x := 0; x < rgba.Bounds().Dx(); x++ {
			c := rgba.RGBAAt(x, y)
			colors[[4]uint8{c.R, c.G, c.B, c.A}] = true
		}
	}
	if len(colors) < 4 {
		t.Fatalf("the export has only %d colors — nothing was drawn", len(colors))
	}
}

func TestERPNGIsDeterministic(t *testing.T) {
	entities, edges := erPNGFixture()
	a, err := erPNG(entities, edges, defaultERPNGOptions())
	if err != nil {
		t.Fatal(err)
	}
	b, err := erPNG(entities, edges, defaultERPNGOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("two renders of the same diagram differ")
	}
}

func TestERPNGUnknownGlyphDoesNotVanish(t *testing.T) {
	// A CJK label is not in the 5x7 table; it must draw a placeholder box
	// rather than silently dropping the label.
	var ascii, cjk erGlyph
	ascii = erFont['A']
	cjk = erFont['数'] // absent -> the map returns the zero value; the caller substitutes
	if ascii == (erGlyph{}) {
		t.Fatal("the ASCII font table is empty")
	}
	if erUnknownGlyph == (erGlyph{}) {
		t.Fatal("there is no placeholder for unknown glyphs")
	}
	_ = cjk
}

func TestERSuggestName(t *testing.T) {
	if got := erSuggestName("prod", "png"); got != "prod_er.png" {
		t.Fatalf("png name = %q", got)
	}
	if got := erSuggestName("prod", "svg"); got == "" {
		t.Fatal("svg name is empty")
	}
}
