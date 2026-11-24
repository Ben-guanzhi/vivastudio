package main

// sqldiag.go — client-side syntax diagnostics for the editor: the same
// scanner that drives the completion says what is still OPEN at the caret.
//
// This is a diagnostics toy by LSP standards (the real errors come from the
// server, and errloc already locates those). But two mistakes are worth
// catching BEFORE the server does, because the server's answer to a missing
// ")" is a parse error far away from the cause: an unclosed string literal
// swallows the rest of the statement, and an unclosed parenthesis makes the
// next clause parse in the wrong place.
//
// The scan is the same one the completion uses, so the diagnostics cost no
// extra pass and can never disagree with it.

import (
	"fmt"
	"strings"
)

// syntaxDiagnostics returns the client-side diagnostics for the text before
// the caret. Empty means nothing to report — which is the normal state.
func syntaxDiagnostics(before string) []string {
	s := scanSQLAt(before)
	var out []string
	if s.InString {
		out = append(out, tr("未闭合的字符串：后面的内容都在字面量里（补一个 ' 结束它）"))
	}
	if s.InComment {
		out = append(out, tr("未闭合的块注释：/* 之后没有对应的 */"))
	}
	if s.ParenDepth > 0 {
		out = append(out, fmt.Sprintf(tr("有 %d 个未闭合的括号"), s.ParenDepth))
	}
	// An UPDATE without SET and a SELECT without FROM are the two shapes a
	// half-typed statement is most often in; they are hints, not errors —
	// the statement may simply not be finished.
	return out
}

// syntaxDiagnosticLine renders the diagnostics as one status line. Empty when
// there is nothing to say: a line that always reads "0 problems" is noise.
func syntaxDiagnosticLine(before string) string {
	diags := syntaxDiagnostics(before)
	return strings.Join(diags, "  ·  ")
}
