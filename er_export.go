package main

// er_export.go — the ER diagram as an SVG file.
//
// The diagram is structured data (entity boxes and FK edges), so it exports
// as SVG rather than a bitmap: a vector file stays sharp at any zoom, its
// text stays selectable, and it needs no pixel read-back from the GPU canvas
// (which the framework does not offer).

import (
	"fmt"
	"html"
	"os"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// erSVGOptions is the export's styling.
type erSVGOptions struct {
	Background string // the page color behind the diagram
	Border     string // the entity and relationship lines
	Header     string // the entity header fill
	Text       string // the text color
	Accent     string // the primary-key marker color
	Title      string // the diagram's title, drawn at the top
}

// defaultERSVGOptions mirrors the application's own light theme.
func defaultERSVGOptions() erSVGOptions {
	return erSVGOptions{
		Background: "#ffffff",
		Border:     "#8a8f98",
		Header:     "#eceef1",
		Text:       "#1c1f24",
		Accent:     "#3d7dd8",
	}
}

// erSVG renders the diagram as an SVG document. The layout is the same one
// the canvas paints (buildERDWithVirtual), so the file and the screen agree.
//
// The output is a complete, standalone SVG: a viewBox sized to the diagram,
// a background, the relationships (below the boxes) and the entity boxes with
// their columns.
func erSVG(entities []erEntity, edges []erEdge, opts erSVGOptions) string {
	// A caller that sets no background wants the whole default style; a
	// caller that sets some of it keeps its own title and colors.
	if opts.Background == "" {
		def := defaultERSVGOptions()
		if opts.Title != "" {
			def.Title = opts.Title
		}
		opts = def
	}
	layout := defaultERDOptions()

	// The diagram's extent: the furthest box, plus room for the title.
	width, height := erdExtent(entities, 1)
	pad := 16.0
	titleH := 0.0
	if opts.Title != "" {
		titleH = 28
	}
	totalW := float64(width) + pad*2
	totalH := float64(height) + pad*2 + titleH

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`,
		totalW, totalH, totalW, totalH)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" fill="%s"/>`, opts.Background)

	// The title, when there is one.
	if opts.Title != "" {
		fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" font-family="Segoe UI, sans-serif" font-size="15" font-weight="600" fill="%s">%s</text>`,
			pad, pad+14, opts.Text, html.EscapeString(opts.Title))
	}

	// The relationships first: they belong under the boxes.
	originX, originY := pad, pad+titleH
	fmt.Fprintf(&b, `<g stroke="%s" stroke-width="1.2" fill="none">`, opts.Border)
	for _, edge := range edges {
		if edge.From < 0 || edge.From >= len(entities) || edge.To < 0 || edge.To >= len(entities) {
			continue
		}
		from, to := entities[edge.From], entities[edge.To]
		fx := originX + float64(from.X+from.W)
		fy := originY + float64(from.Y+from.H*0.55)
		tx := originX + float64(to.X)
		ty := originY + float64(to.Y+to.H*0.55)
		if edge.From == edge.To {
			// A self-reference: the same loop the canvas draws.
			lx := fx + 18
			fmt.Fprintf(&b, `<path d="M %.1f %.1f H %.1f V %.1f H %.1f"/>`,
				fx, fy, lx, ty, tx)
			continue
		}
		midX := fx + (tx-fx)*0.5
		fmt.Fprintf(&b, `<path d="M %.1f %.1f H %.1f V %.1f H %.1f"/>`,
			fx, fy, midX, ty, tx)
	}
	b.WriteString(`</g>`)

	// The entities.
	headerH := float64(layout.HeaderH)
	rowH := float64(layout.RowH)
	for _, e := range entities {
		x := originX + float64(e.X)
		y := originY + float64(e.Y)
		w := float64(e.W)
		h := float64(e.H)
		fmt.Fprintf(&b, `<g>`)
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6" fill="%s" stroke="%s" stroke-width="1"/>`,
			x, y, w, h, opts.Background, opts.Border)
		// The header: a rounded-top rectangle, so the header's top corners
		// match the box's.
		fmt.Fprintf(&b, `<path d="M %.1f %.1f h %.1f a 6 6 0 0 1 6 6 v %.1f h %.1f v %.1f a 6 6 0 0 1 -6 -6 z" fill="%s"/>`,
			x, y, w-12, headerH-6, -(w - 12), -(headerH - 6), opts.Header)
		label := e.Name
		if e.Schema != "" {
			label = e.Schema + "." + e.Name
		}
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-family="Segoe UI, sans-serif" font-size="12" font-weight="600" fill="%s">%s</text>`,
			x+8, y+headerH-10, opts.Text, html.EscapeString(label))
		for i, col := range e.Columns {
			cy := y + headerH + float64(i)*rowH + rowH*0.72
			fill := opts.Text
			mark := ""
			if col.IsPrimaryKey {
				fill = opts.Accent
				mark = "🔑 "
			}
			text := mark + col.Name + "  " + col.Type
			fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-family="Consolas, monospace" font-size="11" fill="%s">%s</text>`,
				x+8, cy, fill, html.EscapeString(text))
		}
		b.WriteString(`</g>`)
	}

	b.WriteString(`</svg>`)
	return b.String()
}

// erSVGSuggestedName is the file name the export dialog proposes: the
// connection's name with the extension.
func erSVGSuggestedName(connName string) string {
	name := strings.TrimSpace(connName)
	if name == "" {
		name = "er"
	}
	// A name that would confuse the file system is replaced.
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return replacer.Replace(name) + ".svg"
}

// pickERExportPath asks for the SVG's destination and remembers it.
// erSuggestName names an export file by format.
func erSuggestName(connName, kind string) string {
	if kind == "png" {
		return strings.TrimSpace(connName) + "_er.png"
	}
	return erSVGSuggestedName(connName)
}

func (m *model) pickERExportPath() {
	connName := ""
	if conn := m.activeConn(); conn != nil {
		connName = conn.Profile.Name
	}
	path, err := app.SaveFile(app.SaveFileOptions{
		Title:            tr("导出 ER 图"),
		SuggestedName:    erSuggestName(connName, m.erExportKind),
		DefaultExtension: m.erExportKind,
	})
	if err != nil {
		if err != app.ErrUnsupported {
			m.erExportErr = err.Error()
		}
		m.requestRepaint()
		return
	}
	if path == "" {
		return // cancelled
	}
	m.erExportPath = path
	m.erExportErr = ""
	m.requestRepaint()
}

// erExportEntities returns the entities and edges to export, honouring a
// cached force layout so the file agrees with what is on screen.
func (m *model) erExportEntities() ([]erEntity, []erEdge, error) {
	entities, edges := buildERDWithVirtual(m.schemas, defaultERDOptions(), m.vFks)
	if m.erForce && m.erForceCache != nil {
		id := struct{ n, e int }{len(entities), len(edges)}
		if m.erForceCacheID == id {
			entities = m.erForceCache
		}
	}
	if len(entities) == 0 {
		return nil, nil, errString(tr("没有可导出的实体"))
	}
	return entities, edges, nil
}

// erExportTitle names the diagram in an exported file.
func (m *model) erExportTitle() string {
	title := tr("ER 图")
	if conn := m.activeConn(); conn != nil {
		title = conn.Profile.Name + " · " + title
	}
	return title
}

// exportERDiagram writes the diagram as an SVG file.
func (m *model) exportERDiagram() {
	path := strings.TrimSpace(m.erExportPath)
	if path == "" {
		m.erExportErr = tr("先选择目标文件")
		m.requestRepaint()
		return
	}
	entities, edges, err := m.erExportEntities()
	if err != nil {
		m.erExportErr = err.Error()
		m.requestRepaint()
		return
	}
	svg := erSVG(entities, edges, erSVGOptions{
		Background: "#ffffff", Border: "#8a8f98", Header: "#eceef1",
		Text: "#1c1f24", Accent: "#3d7dd8", Title: m.erExportTitle(),
	})
	if err := os.WriteFile(path, []byte(svg), 0o644); err != nil {
		m.erExportErr = err.Error()
		m.requestRepaint()
		return
	}
	m.erExportErr = ""
	m.toast.Show(tr("ER 图已导出"), path, ui.ToastSuccess)
	m.requestRepaint()
}

// exportERDiagramPNG writes the diagram as a PNG. It renders from the same
// entities/edges as the SVG and the on-screen canvas, so the file agrees with
// the diagram without needing a pixel read-back from the GPU.
func (m *model) exportERDiagramPNG() {
	path := strings.TrimSpace(m.erExportPath)
	if path == "" {
		m.erExportErr = tr("先选择目标文件")
		m.requestRepaint()
		return
	}
	entities, edges, err := m.erExportEntities()
	if err != nil {
		m.erExportErr = err.Error()
		m.requestRepaint()
		return
	}
	opts := defaultERPNGOptions()
	opts.Title = m.erExportTitle()
	if err := saveERPNG(path, entities, edges, opts); err != nil {
		m.erExportErr = err.Error()
		m.requestRepaint()
		return
	}
	m.erExportErr = ""
	m.toast.Show(tr("ER 图已导出"), path, ui.ToastSuccess)
	m.requestRepaint()
}
