package main

// aicommand.go — the `@ai` editor command.
//
// DBeaver CE ships this and calls it out as the way to generate without
// leaving the editor: type "@ai show monthly revenue by category" on its own
// line, press the command key, and the line becomes SQL. All the desktop
// editions have it, so it is table stakes rather than a PRO nicety.
//
// The command is a LINE, not an inline token: that is what makes the rewrite
// unambiguous. An inline "@ai" inside a string literal or a comment must never
// be interpreted, so only a line whose first non-space text is "@ai " counts.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// aiCommand is one parsed "@ai" directive.
type aiCommand struct {
	// Request is the natural-language text after "@ai".
	Request string
	// Line is the 0-based line the directive sits on.
	Line int
	// Start/End are the byte offsets of the whole line (without its newline),
	// so the caller can replace exactly that span.
	Start, End int
}

// parseAICommand finds the "@ai" directive the caret is on (or the first one
// when the caret is not on a directive line). It returns ok=false when the
// text holds no directive at all.
//
// The caret matters because a script may contain several directives: the one
// the user is looking at is the one they mean.
func parseAICommand(text string, caret int) (aiCommand, bool) {
	lines := strings.Split(text, "\n")
	offset := 0
	caretLine := -1
	// Which line the caret is on (a caret past the end counts as the last).
	for i, line := range lines {
		if caret <= offset+len(line) {
			caretLine = i
			break
		}
		offset += len(line) + 1
	}
	offset = 0
	var first *aiCommand
	for i, line := range lines {
		cmd, ok := parseAICommandLine(line, i, offset)
		if ok {
			if first == nil {
				c := cmd
				first = &c
			}
			if i == caretLine {
				return cmd, true
			}
		}
		offset += len(line) + 1
	}
	if first != nil {
		return *first, true
	}
	return aiCommand{}, false
}

// parseAICommandLine parses one line. A directive is a line whose first
// non-space text is exactly "@ai" followed by whitespace and a request. The
// word boundary matters: "@airport" is not a command.
func parseAICommandLine(line string, index, start int) (aiCommand, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	lead := len(line) - len(trimmed)
	if !strings.HasPrefix(trimmed, "@ai") {
		return aiCommand{}, false
	}
	rest := trimmed[len("@ai"):]
	if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
		return aiCommand{}, false
	}
	request := strings.TrimSpace(rest)
	if request == "" {
		return aiCommand{}, false
	}
	return aiCommand{
		Request: request,
		Line:    index,
		Start:   start + lead,
		End:     start + len(line),
	}, true
}

// applyAICommandResult replaces the directive line with the generated SQL.
// The replacement keeps the line's own indentation, so a directive inside an
// indented block produces an aligned statement instead of jumping to column
// zero.
func applyAICommandResult(text string, cmd aiCommand, indent, sql string) string {
	lines := strings.Split(text, "\n")
	if cmd.Line < 0 || cmd.Line >= len(lines) {
		return text
	}
	// Re-indent every line of the statement by the directive's own indent.
	var body []string
	for _, line := range strings.Split(strings.TrimRight(sql, "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			body = append(body, "")
			continue
		}
		body = append(body, indent+line)
	}
	lines[cmd.Line] = strings.Join(body, "\n")
	return strings.Join(lines, "\n")
}

// aiCommandIndent returns the leading whitespace of the directive's line:
// applyAICommandResult reuses it for the replacement.
func aiCommandIndent(text string, cmd aiCommand) string {
	lines := strings.Split(text, "\n")
	if cmd.Line < 0 || cmd.Line >= len(lines) {
		return ""
	}
	line := lines[cmd.Line]
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

// aiRunCommand executes the "@ai" directive at the caret. The request becomes
// the question and the answer replaces that line, so the editor never loses
// its place.
func (m *model) aiRunCommand() {
	text := m.editorText()
	caret := 0
	if m.queryEditor != nil {
		caret = len([]rune(text))
		if c := m.queryEditor.Caret(); c >= 0 {
			caret = len(string([]rune(text)[:min(c, len([]rune(text)))]))
		}
	}
	cmd, ok := parseAICommand(text, caret)
	if !ok {
		m.toast.Show(tr("没有 @ai 指令"),
			tr("在某一行以 @ai 开头写下你要的查询，再执行本命令"), ui.ToastWarning)
		return
	}
	m.aiCommandPending = &cmd
	m.aiQuestion = cmd.Request
	m.aiRun()
}

// finishAICommand runs when the command's answer lands: the directive line
// becomes the generated SQL.
func (m *model) finishAICommand(sqlStr string) {
	pending := m.aiCommandPending
	m.aiCommandPending = nil
	if pending == nil {
		return
	}
	if strings.TrimSpace(sqlStr) == "" {
		m.toast.Show(tr("模型没有给出 SQL"), tr("@ai 指令保留在原地，可以改个问法"), ui.ToastWarning)
		return
	}
	text := m.editorText()
	replaced := applyAICommandResult(text, *pending, aiCommandIndent(text, *pending), sqlStr)
	m.setEditorText(replaced)
	m.toast.Show(tr("@ai 已生成"), "", ui.ToastSuccess)
	m.requestRepaint()
}
