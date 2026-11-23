package main

// sqlfold_test.go — folding ranges are computed from SQL the same way the
// highlighter reads it: keywords inside strings and comments must not open a
// fold, an unmatched END must not hide the rest of the file, and overlapping
// blocks must not be offered as separate folds.

import (
	"reflect"
	"testing"
)

func TestSQLFoldBlocksCase(t *testing.T) {
	sql := "SELECT\n  CASE WHEN a THEN 1\n    ELSE 2\n  END AS x\nFROM t"
	got := sqlFoldBlocks(sql)
	want := []foldBlock{{Header: 1, LastLine: 3, Kind: "CASE"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("folds = %+v, want %+v", got, want)
	}
}

func TestSQLFoldBlocksBeginEnd(t *testing.T) {
	sql := "BEGIN\n  SELECT 1;\n  SELECT 2;\nEND;"
	got := sqlFoldBlocks(sql)
	want := []foldBlock{{Header: 0, LastLine: 3, Kind: "BEGIN"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("folds = %+v, want %+v", got, want)
	}
}

func TestSQLFoldBlocksIgnoresStringsAndComments(t *testing.T) {
	// CASE/END inside a string literal or a comment are not real blocks.
	sql := "SELECT 'CASE WHEN x END', -- CASE ... END\n  a\nFROM t"
	if got := sqlFoldBlocks(sql); len(got) != 0 {
		t.Fatalf("folds from a string and a comment: %+v", got)
	}
}

func TestSQLFoldBlocksIgnoresUnmatchedEnd(t *testing.T) {
	sql := "SELECT 1;\nEND;\nSELECT 2;"
	if got := sqlFoldBlocks(sql); len(got) != 0 {
		t.Fatalf("a bare END opened a fold: %+v", got)
	}
}

func TestSQLFoldBlocksIgnoresUnclosedOpener(t *testing.T) {
	sql := "SELECT\n  CASE WHEN a THEN 1\nFROM t"
	if got := sqlFoldBlocks(sql); len(got) != 0 {
		t.Fatalf("an unclosed CASE produced a fold: %+v", got)
	}
}

func TestSQLFoldBlocksSameLineHasNothingToHide(t *testing.T) {
	sql := "SELECT CASE WHEN a THEN 1 ELSE 2 END FROM t"
	if got := sqlFoldBlocks(sql); len(got) != 0 {
		t.Fatalf("a single-line fold was offered: %+v", got)
	}
}

func TestSQLFoldBlocksNestedKeepsTheOuter(t *testing.T) {
	// A nested CASE inside a CASE produces overlapping ranges. Only the
	// outer one may be offered: the framework cannot draw overlapping folds.
	sql := "SELECT\n  CASE WHEN a THEN\n    CASE WHEN b THEN 1 ELSE 2 END\n    ELSE 3\n  END\nFROM t"
	got := sqlFoldBlocks(sql)
	if len(got) != 1 {
		t.Fatalf("folds = %+v, want just the outer block", got)
	}
	if got[0].Header != 1 || got[0].LastLine != 4 {
		t.Fatalf("outer fold = %+v, want lines 1..4 (0-based)", got[0])
	}
}

func TestSQLFoldBlocksSiblingsAreSorted(t *testing.T) {
	sql := "SELECT\n  CASE WHEN a THEN 1\n  END AS x,\n  CASE WHEN b THEN 2\n  END AS y\nFROM t"
	got := sqlFoldBlocks(sql)
	if len(got) != 2 {
		t.Fatalf("folds = %+v, want two sibling blocks", got)
	}
	if got[0].Header != 1 || got[0].LastLine != 2 ||
		got[1].Header != 3 || got[1].LastLine != 4 {
		t.Fatalf("sibling folds out of order: %+v", got)
	}
}

func TestSQLFoldBlocksHandlesMixedLineEndings(t *testing.T) {
	sql := "SELECT\r\n  CASE WHEN a THEN 1\r\n  END\r\nFROM t"
	got := sqlFoldBlocks(sql)
	if len(got) != 1 || got[0].Header != 1 || got[0].LastLine != 2 {
		t.Fatalf("folds = %+v, want lines 1..2 (0-based)", got)
	}
}

func TestSQLFoldBlocksEmptyInput(t *testing.T) {
	if got := sqlFoldBlocks(""); len(got) != 0 {
		t.Fatalf("empty SQL produced folds: %+v", got)
	}
}
