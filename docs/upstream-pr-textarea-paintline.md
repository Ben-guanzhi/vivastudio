# PR：导出 TextareaSnapshot 的行绘制钩子，让声明式 textarea 支持原地语法着色

> 面向 [vivaui/viva](https://github.com/vivaui/viva) 上游。这是 VivaStudio（一个基于 Viva 的数据库客户端）为给 SQL 编辑器做「编辑时原地着色」而需要的框架改动。改动极小、向后兼容，且**接通的是一个已经存在但从未被使用的钩子**。

## 背景 / 动机

`components.TextareaSnapshot` 已经有一个**逐行自绘**的回调字段：

```go
type TextareaSnapshot struct {
	paintLine func(*gfx.Canvas, string, gfx.Rect, gfx.TextStyle)
	// …
}
```

绘制时它会优先走这个回调（`textareaPaintRows`）：

```go
if snapshot.paintLine != nil {
	snapshot.paintLine(canvas, line, labelBounds, style)
} else {
	canvas.Label(line, labelBounds, style)
}
```

框架也**早就具备 run 级文本绘制**：`gfx.Canvas.LabelRuns(value, bounds, style, cellWidth, runs []TextRun)`，每个 run 有独立颜色/粗细/斜体。

问题是：`paintLine` 是**私有字段**，`ui` 层也没有透出它的途径。于是外部应用无法让一个声明式 textarea（`ui.TextArea` / `frame.FieldArea`）逐行自绘——想做原地语法着色，只能另起一个只读的 `components.CodeEditor` 镜像视图，编辑体验割裂。

**这正是 `paintLine` 当初被预留的用途，但它从未被接通。** 全模块搜索确认：`paintLine` 只有声明与读取，**没有任何赋值点**——它是一个死钩子。

## 改动

两处，都不改变任何现有行为（`paintLine` 无内部使用者，nil 回调仍走原来的 `canvas.Label`）：

### 1. `components/textarea.go` — 把钩子导出

```diff
 type TextareaSnapshot struct {
-	paintLine     func(*gfx.Canvas, string, gfx.Rect, gfx.TextStyle)
+	// PaintLine paints one row of the text instead of the ordinary label.
+	// The callback receives the row's text, the rectangle it occupies and the
+	// style it would be drawn in; it draws the row however it likes (runs of
+	// different colors, for a syntax-highlighted editor). A nil callback
+	// paints the row as plain text.
+	//
+	// The row's rectangle is the whole line: a callback that draws runs of
+	// different widths lays them out itself (see Canvas.LabelRuns, which does
+	// it for a fixed-pitch row).
+	PaintLine   func(*gfx.Canvas, string, gfx.Rect, gfx.TextStyle)
 	ID            gfx.ID
```

```diff
-		if snapshot.paintLine != nil {
-			snapshot.paintLine(canvas, line, labelBounds, style)
+		if snapshot.PaintLine != nil {
+			snapshot.PaintLine(canvas, line, labelBounds, style)
 		} else {
 			canvas.Label(line, labelBounds, style)
 		}
```

### 2. `ui/field.go` — 让 `ui.Field` 透传它

```diff
 type Field struct {
 	// Secure shows bullets instead of the text and keeps it out of accessibility.
 	Secure bool
 
+	// PaintLine paints one row of a FieldArea instead of the ordinary label,
+	// so a textarea can be syntax-highlighted in place: the callback receives
+	// the row's text, the rectangle it occupies and the style it would be
+	// drawn in, and draws the row itself (runs of different colors). A nil
+	// callback paints the row as plain text.
+	//
+	// The row is drawn before the selection and the caret, which the field
+	// paints itself, so a highlighted row keeps the caret and the selection
+	// on top of it.
+	PaintLine func(*gfx.Canvas, string, gfx.Rect, gfx.TextStyle)
+
 	editor *text.Editor
```

```diff
 	return f.Textarea(components.TextareaSnapshot{
 		// …
 		CompositionStart: input.CompositionStart, CompositionEnd: input.CompositionEnd,
+		PaintLine: field.PaintLine,
 	})
```

## 为什么这样设计

- **为什么不直接用一个新元素？** 因为 textarea 的输入、光标、选区、IME、撤销、多行滚动都由 `ui.Field` 拥有并工作得很好。着色只需要在**最后一步**（画一行）换一个画法。导出已有的钩子是最小侵入的做法——不动输入路径，只开一个绘制出口。
- **为什么是逐行回调而不是 `[]TextRun` 字段？** 逐行回调把「怎么把一行切成 run」的自由度留给调用方：不同语言的词法不同，且调用方往往已经缓存了行→run 的映射。框架只需在画每一行时问一句「这行你想自己画吗」。
- **向后兼容**：`paintLine` 无任何内部或外部使用者（私有），重命名导出对任何人都不构成破坏；`PaintLine` 为 nil 时行为与今天完全一致。

## 使用示例（来自 VivaStudio 的 SQL 编辑器）

```go
m.query.PaintLine = func(canvas *gfx.Canvas, line string, bounds gfx.Rect, style gfx.TextStyle) {
	runs := sqlLineRuns(line, style) // 词法分析 → 覆盖整行的 []gfx.TextRun
	cellWidth, _ := canvas.MonoCellSize(style.Size, style.MonoFace)
	canvas.LabelRuns(line, bounds, style, cellWidth, runs)
}
ui.TextArea(c, &m.query, "SQL", "…").Grow(1).FillWidth().Mono()
```

光标与选区仍由框架画在着色之上，输入/IME/撤销不受影响。

## 测试

VivaStudio 侧用 headless driver 断言**着色确实到达画布**：绘制后的帧里 `Snapshot.Runs` 带着 token 的颜色；把 `PaintLine` 置 nil 后这些颜色消失。若上游愿意，可加一个 `components` 层的单测：给一个带 `PaintLine` 的 snapshot，断言回调被每行调用一次、且 nil 时走 `canvas.Label`。

## 落地后

VivaStudio 当前用 `go.mod` 的 `replace` 指向一份带此改动的本地副本（`viva-local/`）。上游合并并发版后，删掉 `replace` 与副本即可无缝切回官方版本——**这个 PR 的目的就是让那份副本可以消失**。
