package main

// producticon.go — VivaStudio's product icon, drawn in code.
//
// Shipping an icon as generated pixels rather than a binary blob keeps it
// reviewable and deterministic: the same code gives the same picture, and a
// test can assert the pixels. The picture is a database stack (three disks)
// with a sliding query caret across it — the product in one glance: a SQL
// editor that moves through data.
//
// Viva's WindowIcon takes straight RGBA, top row first, and a 512px square
// stays sharp wherever the desktop shows it.

import (
	"image"
	"image/color"
	"math"

	"github.com/vivaui/viva/app"
)

// iconSize is the generated icon's edge. Large enough for a taskbar or
// launcher at any scale, small enough to build in microseconds.
const iconSize = 512

// iconColor is one straight-alpha RGBA sample.
type iconColor struct{ r, g, b, a float64 }

func (c iconColor) rgba() color.RGBA {
	clamp := func(v float64) uint8 {
		if v <= 0 {
			return 0
		}
		if v >= 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	return color.RGBA{clamp(c.r), clamp(c.g), clamp(c.b), clamp(c.a)}
}

// vivaBlue / vivaCyan are the product's accent pair: the deep database blue
// and the bright query cyan used by the editor's caret and highlights.
var (
	vivaDeep  = iconColor{16, 28, 58, 255}
	vivaBlue  = iconColor{34, 96, 190, 255}
	vivaCyan  = iconColor{64, 222, 232, 255}
	vivaWhite = iconColor{235, 248, 255, 255}
)

// productIconRGBA renders the icon as iconSize*iconSize*4 bytes.
func productIconRGBA() []byte {
	img := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))
	drawIcon(img)
	pixels := make([]byte, 0, iconSize*iconSize*4)
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			c := img.RGBAAt(x, y)
			pixels = append(pixels, c.R, c.G, c.B, c.A)
		}
	}
	return pixels
}

// drawIcon paints the background, the three database disks and the caret.
func drawIcon(img *image.RGBA) {
	const s = float64(iconSize)
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			// A diagonal gradient: darker at the top-left where the light
			// falls away, with a subtle radial lift behind the stack.
			t := (float64(x) + float64(y)) / (2 * s)
			dx, dy := float64(x)/s-0.52, float64(y)/s-0.46
			glow := math.Exp(-(dx*dx+dy*dy)*9) * 26
			base := iconColor{
				r: vivaDeep.r + t*vivaBlue.r*0.34 + glow,
				g: vivaDeep.g + t*vivaBlue.g*0.34 + glow*1.2,
				b: vivaDeep.b + t*vivaBlue.b*0.34 + glow*1.4,
				a: 255,
			}
			img.Set(x, y, base.rgba())
		}
	}

	// Three disks: rounded rectangles with an elliptical top, stacked with
	// a small vertical offset — the classic database silhouette.
	diskW, diskH := 300.0, 76.0
	centerX := s * 0.47
	for i := 0; i < 3; i++ {
		top := 118.0 + float64(i)*104
		drawDisk(img, centerX, top, diskW, diskH, i)
	}

	// The query caret: a bright cyan vertical bar with a comet trail that
	// sweeps across the disks, plus a small blinking block at its head.
	drawCaret(img)
}

// drawDisk paints one database disk with a soft outline and a highlight rim.
func drawDisk(img *image.RGBA, cx, top, w, h float64, index int) {
	for y := int(top) - 4; y < int(top+h)+5; y++ {
		for x := int(cx-w/2) - 4; x < int(cx+w/2)+5; x++ {
			if x < 0 || y < 0 || x >= iconSize || y >= iconSize {
				continue
			}
			fx, fy := float64(x), float64(y)
			// Ellipse for the top face; the body is the lower half.
			rx, ry := w/2, h/2
			ey := (fy - top) / ry
			ex := (fx - cx) / rx
			if ey < 0 {
				// Upper face of the disk.
				if ex*ex+ey*ey > 1 {
					continue
				}
			} else if math.Abs(ex) > 1 || fy > top+h {
				continue
			}
			shade := 1 - 0.32*ey
			edge := math.Abs(ex)*0.16 + 0.06
			brightness := shade - edge
			c := iconColor{
				r: vivaBlue.r*brightness + 24,
				g: vivaBlue.g*brightness + 30,
				b: vivaBlue.b*brightness + 42,
				a: 255,
			}
			if ey < -0.55 {
				// A cyan rim on the upper-left of each disk.
				c = iconColor{r: vivaCyan.r * 0.8, g: vivaCyan.g * 0.85, b: vivaCyan.b, a: 255}
			}
			img.Set(x, y, c.rgba())
		}
	}
	_ = index
}

// drawCaret paints the moving query cursor over the stack.
func drawCaret(img *image.RGBA) {
	cx := 330.0
	// A bright vertical caret with a soft trail.
	for y := 96; y < 400; y++ {
		for x := int(cx) - 10; x <= int(cx)+10; x++ {
			if x < 0 || y < 0 || x >= iconSize || y >= iconSize {
				continue
			}
			d := math.Abs(float64(x) - cx)
			intensity := math.Exp(-d * d / 12)
			c := iconColor{
				r: vivaDeep.r + (vivaCyan.r-vivaDeep.r)*intensity,
				g: vivaDeep.g + (vivaCyan.g-vivaDeep.g)*intensity,
				b: vivaDeep.b + (vivaCyan.b-vivaDeep.b)*intensity,
				a: 255,
			}
			img.Set(x, y, c.rgba())
		}
	}
	// A hollow square at the caret's head: the "block cursor".
	for y := 74; y <= 104; y++ {
		for x := int(cx) - 15; x <= int(cx)+15; x++ {
			if x < 0 || y < 0 || x >= iconSize || y >= iconSize {
				continue
			}
			onBorder := x <= int(cx)-12 || x >= int(cx)+12 || y <= 77 || y >= 101
			if onBorder {
				img.Set(x, y, vivaWhite.rgba())
			} else {
				img.Set(x, y, vivaCyan.rgba())
			}
		}
	}
}

// productWindowIcon returns the icon in the shape Viva's Config wants.
func productWindowIcon() app.WindowIcon {
	return app.WindowIcon{Size: iconSize, RGBA: productIconRGBA()}
}
