package main

// sqlfold.go — fold ranges for the read-only SQL highlight view.
//
// The framework's CodeEditor already renders fold gutters, disclosure buttons
// and hidden line ranges; what it needs from the caller is the range list and
// the click handling. This file computes the ranges from SQL text, using the
// same tokenizer the highlighter uses, so a CASE or BEGIN inside a string or
// comment never opens a fold.
//
// The folding is a VIEW concern: it never changes the editor's text or the
// statement that runs. It only decides which lines the read-only view draws.

import "sort"

// foldBlock is one collapsible region: the header line stays visible and the
// lines after it, through LastLine, are hidden when collapsed. Line numbers
// are 0-based logical lines — the unit components.CodeEditor uses for both
// FoldedLines and FoldMarkers.
type foldBlock struct {
	Header, LastLine int // 0-based logical line numbers
	Kind             string
}

// sqlBlockOpener is a keyword that opens a fold with a matching END.
// BEGIN and CASE both close with END, so they share one stack.
var sqlBlockOpeners = map[string]bool{"CASE": true, "BEGIN": true}

// sqlFoldBlocks pairs CASE/BEGIN with END across a SQL text and returns one
// block per matched pair whose header and end are on different lines. Blocks
// are sorted by header and never overlap: a nested CASE inside a BEGIN yields
// two blocks, the inner one first by header, and the caller drops a block if
// it would enclose another that is already listed with the same header.
//
// Unmatched keywords (a bare END in a dialect fragment) are ignored rather
// than folding the rest of the file — a wrong fold hides real SQL.
func sqlFoldBlocks(value string) []foldBlock {
	toks := tokenizeSQL(value)
	type frame struct {
		word string
		line int
	}
	var stack []frame
	var out []foldBlock

	// Convert a token's byte start into a 0-based logical line number. Walking
	// once keeps this O(len(text)) instead of counting newlines per token.
	lineAt := make([]int, len(value)+1)
	line := 0
	for i := 0; i < len(value); i++ {
		lineAt[i] = line
		if value[i] == '\n' {
			line++
		}
	}
	lineAt[len(value)] = line

	for _, t := range toks {
		if t.Kind != tokKeyword {
			continue
		}
		word := value[t.Start:t.End]
		switch {
		case sqlBlockOpeners[word]:
			stack = append(stack, frame{word: word, line: lineAt[t.Start]})
		case word == "END" && len(stack) > 0:
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			last := lineAt[t.Start]
			// A block that starts and ends on one line has nothing to hide.
			if last > open.line {
				out = append(out, foldBlock{Header: open.line, LastLine: last, Kind: open.word})
			}
		}
	}
	// tokenizeSQL walks left to right, so ENDs close the innermost opener and
	// out comes sorted by END line. Fold ranges must be sorted by HEADER and
	// must not overlap; keep the outermost block when one encloses another.
	sortFoldBlocks(out)
	return out
}

// sortFoldBlocks orders blocks by header and discards an inner block whose
// range lies completely inside a previously kept one. Keeping the outer range
// matches an editor's "fold the whole block" gesture and avoids overlapping
// ranges, which the framework cannot render.
func sortFoldBlocks(blocks []foldBlock) []foldBlock {
	sort.SliceStable(blocks, func(i, j int) bool {
		if blocks[i].Header != blocks[j].Header {
			return blocks[i].Header < blocks[j].Header
		}
		return blocks[i].LastLine > blocks[j].LastLine
	})
	out := blocks[:0]
	for _, b := range blocks {
		if len(out) > 0 {
			last := out[len(out)-1]
			if b.Header >= last.Header && b.LastLine <= last.LastLine {
				continue // nested inside a kept block
			}
		}
		out = append(out, b)
	}
	return out
}
