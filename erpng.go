package main

// erpng.go — the ER diagram as a PNG file.
//
// The framework's canvas records paint commands rather than pixels, so there
// is no read-back to make a bitmap from what is on screen. Instead PNG is
// rendered from the SAME erEntity/erEdge data and the SAME layout the SVG
// exporter uses: the file agrees with the diagram without depending on a GPU.
//
// Text uses a small built-in 5x7 bitmap font. CJK table names are drawn as a
// neutral glyph rather than dropped — a PNG that silently omits a label is
// worse than one with a placeholder.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
)

// erPNGOptions mirrors the SVG exporter's palette.
type erPNGOptions struct {
	Background, Border, Header, Text, Accent color.RGBA
	Title                                    string
	Scale                                    int // pixels per diagram unit
}

func defaultERPNGOptions() erPNGOptions {
	return erPNGOptions{
		Background: color.RGBA{255, 255, 255, 255},
		Border:     color.RGBA{138, 143, 152, 255},
		Header:     color.RGBA{236, 238, 241, 255},
		Text:       color.RGBA{28, 31, 36, 255},
		Accent:     color.RGBA{61, 125, 216, 255},
		Scale:      2,
	}
}

// erPNG renders the diagram to a PNG byte slice.
func erPNG(entities []erEntity, edges []erEdge, opts erPNGOptions) ([]byte, error) {
	if opts.Scale < 1 {
		opts.Scale = 2
	}
	w, h := erdExtent(entities, 1)
	titleH := float32(0)
	if strings.TrimSpace(opts.Title) != "" {
		titleH = 26
	}
	width := int(w)*opts.Scale + 2*16*opts.Scale
	height := int(h+titleH)*opts.Scale + 2*16*opts.Scale
	if width < 32 || height < 32 {
		width, height = 32, 32
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	drawFill(img, img.Bounds(), opts.Background)
	ox, oy := 16*opts.Scale, (16+int(titleH))*opts.Scale

	// Relationships first, so entity boxes cover their ends.
	s := opts.Scale
	for _, e := range edges {
		if e.From < 0 || e.To < 0 || e.From >= len(entities) || e.To >= len(entities) {
			continue
		}
		a, b := entities[e.From], entities[e.To]
		ax, ay := int((a.X+a.W/2)*float32(s))+ox, int((a.Y+a.H/2)*float32(s))+oy
		bx, by := int((b.X+b.W/2)*float32(s))+ox, int((b.Y+b.H/2)*float32(s))+oy
		drawLine(img, ax, ay, bx, by, opts.Border)
	}

	for i := range entities {
		drawERPNGEntity(img, entities[i], ox, oy, s, opts)
	}
	if strings.TrimSpace(opts.Title) != "" {
		drawERPNGText(img, 16*s, 8*s, opts.Title, opts.Text, s)
	}
	return encodePNG(img)
}

// encodePNG encodes an RGBA image into PNG bytes.
func encodePNG(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// drawERPNGEntity paints one entity box and its columns.
func drawERPNGEntity(img *image.RGBA, e erEntity, ox, oy, s int, opts erPNGOptions) {
	x, y := int(e.X*float32(s))+ox, int(e.Y*float32(s))+oy
	w, h := int(e.W*float32(s)), int(e.H*float32(s))
	drawFill(img, image.Rect(x, y, x+w, y+h), opts.Background)
	drawRect(img, x, y, w, h, opts.Border)
	headerH := 28 * s
	drawFill(img, image.Rect(x+1, y+1, x+w-1, y+headerH), opts.Header)
	drawERPNGText(img, x+6*s, y+7*s, e.Name, opts.Text, s)
	for i, c := range e.Columns {
		cy := y + headerH + i*20*s + 4*s
		if cy+7*s > y+h {
			break
		}
		col := opts.Text
		if c.IsPrimaryKey {
			col = opts.Accent
		}
		drawERPNGText(img, x+6*s, cy, c.Name, col, s)
	}
}

// drawFill fills a rectangle.
func drawFill(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.Set(x, y, c)
		}
	}
}

// drawRect outlines a rectangle.
func drawRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for i := 0; i < w; i++ {
		img.Set(x+i, y, c)
		img.Set(x+i, y+h-1, c)
	}
	for i := 0; i < h; i++ {
		img.Set(x, y+i, c)
		img.Set(x+w-1, y+i, c)
	}
}

// drawLine paints a Bresenham line.
func drawLine(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	dx, dy := absInt(x1-x0), absInt(y1-y0)
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	err := dx - dy
	for {
		if x0 >= 0 && y0 >= 0 && x0 < img.Bounds().Dx() && y0 < img.Bounds().Dy() {
			img.Set(x0, y0, c)
		}
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// saveERPNG writes the diagram as a PNG file.
func saveERPNG(path string, entities []erEntity, edges []erEdge, opts erPNGOptions) error {
	data, err := erPNG(entities, edges, opts)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
