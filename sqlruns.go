package main

// sqlruns.go — the SQL editor's in-place colouring.
//
// The editor's rows are painted by the framework, one row at a time. This
// file turns a row of SQL into the runs the canvas draws: the keyword, the
// string, the number, the comment and the variable each keep their own
// colour, and the plain text between them keeps the theme's.
//
// The runs are the framework's own TextRun: a run names the columns it
// starts at, how many bytes and cells it spans, and how it is painted. The
// canvas lays them out on a fixed-pitch grid, which is what the editor's
// monospaced face is.

import (
	"strings"

	"github.com/vivaui/viva/gfx"
)

// sqlRunStyle describes one token kind's painting.
type sqlRunStyle struct {
	Color  gfx.Color
	Weight float32
	Italic bool
}

// sqlRunStyles maps a token kind to its painting. The plain text keeps the
// style the framework handed over (the theme's foreground), so the editor
// looks the same as any other field between the highlighted tokens.
func sqlRunStyles() map[int]sqlRunStyle {
	return map[int]sqlRunStyle{
		tokKeyword:  {Color: tokenColor(tokKeyword)},
		tokString:   {Color: tokenColor(tokString)},
		tokNumber:   {Color: tokenColor(tokNumber)},
		tokComment:  {Color: tokenColor(tokComment), Italic: true},
		tokVariable: {Color: tokenColor(tokVariable)},
	}
}

// sqlLineRuns turns one row of SQL into the runs that paint it.
//
// The runs cover the row's text in order: a token's run spans its bytes, and
// the plain text between the tokens gets runs of its own so that the whole
// row is covered (the canvas expects the runs to cover the text).
//
// The columns are counted in cells, not bytes: the canvas puts a run on the
// fixed-pitch grid, and a character outside ASCII takes two cells.
func sqlLineRuns(line string, base gfx.TextStyle, styles map[int]sqlRunStyle) []gfx.TextRun {
	if line == "" {
		return nil
	}
	toks := tokenizeSQL(line)
	runs := make([]gfx.TextRun, 0, len(toks)*2+1)
	// The plain text before the first token.
	prev := 0
	for _, tok := range toks {
		if tok.Start > prev {
			runs = append(runs, sqlPlainRun(line[prev:tok.Start], base))
		}
		runStyle, ok := styles[tok.Kind]
		if !ok {
			runs = append(runs, sqlPlainRun(line[tok.Start:tok.End], base))
		} else {
			runs = append(runs, sqlStyledRun(line[tok.Start:tok.End], runStyle))
		}
		prev = tok.End
	}
	if prev < len(line) {
		runs = append(runs, sqlPlainRun(line[prev:], base))
	}
	// The columns are the runs' places in the row.
	column := int32(0)
	for i := range runs {
		runs[i].Column = column
		column += runs[i].Cells
	}
	return runs
}

// sqlPlainRun is one run of ordinary text: the style the framework handed
// over (the theme's foreground).
func sqlPlainRun(text string, style gfx.TextStyle) gfx.TextRun {
	return gfx.TextRun{
		Bytes:  int32(len(text)),
		Cells:  int32(sqlCellCount(text)),
		Color:  style.Color,
		Weight: style.Weight,
	}
}

// sqlStyledRun is one run of a token: its own colour, weight and slant.
func sqlStyledRun(text string, style sqlRunStyle) gfx.TextRun {
	return gfx.TextRun{
		Bytes:  int32(len(text)),
		Cells:  int32(sqlCellCount(text)),
		Color:  style.Color,
		Weight: style.Weight,
		Italic: style.Italic,
	}
}

// sqlCellCount is how many fixed-pitch cells a piece of text takes: one per
// ASCII character, two for a character outside it (the canvas puts a wide
// character on two cells).
func sqlCellCount(text string) int {
	cells := 0
	for _, r := range text {
		if r < 0x80 {
			cells++
			continue
		}
		cells += 2
	}
	return cells
}

// paintSQLLine paints one row of the SQL editor with its runs.
//
// It is the callback the field hands the framework: the row's text, the
// rectangle it occupies and the style it would be drawn in. The canvas draws
// the runs on the fixed-pitch grid, so the row lines up with the editor's
// monospaced face.
func (m *model) paintSQLLine(canvas *gfx.Canvas, line string, bounds gfx.Rect, style gfx.TextStyle) {
	if canvas == nil {
		return
	}
	styles := sqlRunStyles()
	runs := sqlLineRuns(line, style, styles)
	if len(runs) == 0 {
		canvas.Label(line, bounds, style)
		return
	}
	// The cell width of the editor's face: the runs are laid out on it.
	cellWidth, _ := canvas.MonoCellSize(style.Size, style.MonoFace)
	canvas.LabelRuns(line, bounds, style, cellWidth, runs)
}

// sqlEditorPaintLine is the model's painter bound to the query field. The
// field holds it, so the framework asks for every row it paints.
func (m *model) sqlEditorPaintLine(canvas *gfx.Canvas, line string, bounds gfx.Rect, style gfx.TextStyle) {
	m.paintSQLLine(canvas, line, bounds, style)
}

// sqlPlainText is the text the editor shows when the colouring is off: the
// same text, plainly.
func sqlPlainText(text string) string {
	return strings.TrimRight(text, "\n")
}
