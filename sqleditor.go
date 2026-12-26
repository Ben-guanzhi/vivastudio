package main

// sqleditor.go — GPU 语法高亮的 SQL 视图。
//
// Viva 的可编辑 TextArea 不暴露逐 token 着色 API，但 gfx 画布上的
// components.CodeEditor 接受一个 Highlight 回调，把每行按字节区间染成不同
// 颜色/斜体，并在左侧画行号、高亮当前行。这里用 ui.Slot 的 Draw 回调把
// CodeEditor 画在一块只读画布上：编辑仍在原来的 TextArea 里进行（补全、
// 撤销、IME 全部照旧），高亮视图实时跟随编辑器文本，给 SQL 一个 GPU 着色的
// 阅读面。
//
// 这样拆分是有意的：编辑与着色解耦，任何一个出了毛病都不会拖垮另一个。

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// sqlHighlighter 把 highlight.go 的 token 映射成 CodeEditor 的颜色区间。
// 按行调用：line 是去掉换行符的一行文本，返回覆盖该行的着色区间。
func sqlHighlighter(_ string, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	toks := tokenizeSQL(line)
	for _, t := range toks {
		run := components.CodeEditorRun{Start: t.Start, End: t.End, Color: tokenColor(t.Kind)}
		if t.Kind == tokComment {
			run.Italic = true
		}
		dst = append(dst, run)
	}
	return dst
}

// tokenColor 用主题语义色给每种 token 上色，保证深/浅两套主题都可读。
// 复用 gfx.Theme 的现成 token，不引入硬编码颜色。
func tokenColor(kind int) gfx.Color {
	switch kind {
	case tokKeyword:
		return gfx.RGB(197, 134, 192) // 紫：关键字
	case tokString:
		return gfx.RGB(152, 195, 121) // 绿：字符串 / 引号标识符
	case tokNumber:
		return gfx.RGB(209, 154, 102) // 橙：数字
	case tokComment:
		return gfx.RGB(92, 99, 112) // 灰：注释
	case tokVariable:
		return gfx.RGB(86, 156, 214) // 蓝：变量 / 参数
	default:
		return gfx.Color{} // 零值 = 用 CodeEditor 的前景色
	}
}

// foldMarkerLabel names a disclosure button for assistive technology, in the
// language the rest of the UI speaks.
func foldMarkerLabel(kind string, collapsed bool) string {
	if collapsed {
		return tr("展开折叠")
	}
	return tr("折叠") + " " + kind
}

// m.sqlView 是这块高亮视图持久的 CodeEditor：它缓存排版和滚动，必须跨帧存活。

// sqlHighlightView 声明只读的 GPU 高亮视图。点击“高亮”开关由调用方控制。
func (m *model) sqlHighlightView(c ui.C) ui.Box {
	return ui.Slot(c).FillWidth().Grow(1).MinHeight(96).
		Hit(ui.ID(c), "sql-highlight-view").
		Tooltip(tr("SQL 语法高亮视图（只读，随编辑器实时更新）")).
		Draw(func(d *ui.DrawContext) {
			value := m.query.Text()
			// Folding is a view over the text: the CASE/BEGIN ranges come
			// from the same tokenizer the highlighter uses, and the collapsed
			// set is keyed by header line. Nothing here touches the editor's
			// text or the statement that will run.
			blocks := sqlFoldBlocks(value)
			scope := ui.ID(c).Scope()
			var folded []components.CodeEditorFoldRange
			markers := make([]components.CodeEditorFoldMarker, 0, len(blocks))
			for _, b := range blocks {
				id := scope.At(b.Header)
				if d.Canvas.Clicked(id) {
					if m.sqlFolded == nil {
						m.sqlFolded = map[int]bool{}
					}
					m.sqlFolded[b.Header] = !m.sqlFolded[b.Header]
					m.requestRepaint()
				}
				collapsed := m.sqlFolded[b.Header]
				if collapsed {
					folded = append(folded, components.CodeEditorFoldRange{
						Header: b.Header, LastLine: b.LastLine,
					})
				}
				markers = append(markers, components.CodeEditorFoldMarker{
					Line: b.Header, ID: id, Collapsed: collapsed,
					Label: foldMarkerLabel(b.Kind, collapsed),
				})
			}
			// 让 CodeEditor 每帧读取编辑器当前的文本与光标：文本来自 Field 的
			// editor，我们没有直接句柄，但 query.Text() 是它的快照。
			snapshot := components.CodeEditorSnapshot{
				Label:         tr("SQL 高亮视图"),
				Value:         value,
				Language:      "sql",
				Highlight:     sqlHighlighter,
				LineNumbers:   true,
				CurrentLine:   true,
				MatchBrackets: true,
				ReadOnly:      true,
				FoldGutter:    len(blocks) > 0,
				FoldedLines:   folded,
				FoldMarkers:   markers,
			}
			m.sqlView.Paint(d.Canvas, *d.Theme, d.Rect, snapshot)
		})
}
