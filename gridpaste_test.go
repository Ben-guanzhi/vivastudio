package main

// gridpaste_test.go — TSV paste parsing and the UPDATE each pasted cell
// becomes. The highlight is on safety: an oversized block is bounded before
// any write, and a row with no key produces no statement.

import (
	"strings"
	"testing"
)

func TestParsePasteBlock(t *testing.T) {
	got := parsePasteBlock("a\tb\nc\t\td\n")
	want := [][]string{{"a", "b"}, {"c", "", "d"}}
	if len(got) != len(want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	for i := range want {
		if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
			t.Fatalf("row %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestParsePasteBlockCRLF(t *testing.T) {
	got := parsePasteBlock("a\tb\r\nc\td")
	if len(got) != 2 || got[0][1] != "b" || got[1][0] != "c" {
		t.Fatalf("CRLF block = %v", got)
	}
}

func TestParsePasteBlockEmpty(t *testing.T) {
	if got := parsePasteBlock(""); got != nil {
		t.Fatalf("empty text gave %v", got)
	}
}

func TestPasteUpdateQuotesEverything(t *testing.T) {
	stmt, ok := pasteUpdate("users", "order", "id", "O'Brien", "1' OR '1'='1")
	if !ok {
		t.Fatal("no statement")
	}
	// Both the value and the key are escaped as literals; the identifier from
	// the catalog is quoted, so a reserved word is safe.
	if !strings.Contains(stmt, `"users" SET "order" = 'O''Brien'`) {
		t.Fatalf("value not escaped: %s", stmt)
	}
	if !strings.Contains(stmt, `WHERE "id" = '1'' OR ''1''=''1';`) {
		t.Fatalf("key not escaped: %s", stmt)
	}
}

func TestPasteUpdateRefusesMissingNames(t *testing.T) {
	for _, tc := range [][3]string{{"", "c", "id"}, {"t", "", "id"}, {"t", "c", ""}} {
		if _, ok := pasteUpdate(tc[0], tc[1], tc[2], "v", "k"); ok {
			t.Fatalf("a missing name was accepted: %v", tc)
		}
	}
}

func TestPasteUpdateKeepsTheNullMark(t *testing.T) {
	stmt, _ := pasteUpdate("t", "c", "id", NULLMark, "1")
	if !strings.Contains(stmt, "= NULL") {
		t.Fatalf("the NULL mark became a string: %s", stmt)
	}
}

func TestPasteCellCountBoundsTheBlock(t *testing.T) {
	block := [][]string{{"a", "", "c"}, {"d", "e", "f"}}
	// The grid has 2 rows and 2 columns: the rest is out of range.
	if got := pasteCellCount(block, 2, 2); got != 3 {
		t.Fatalf("non-empty cells in range = %d, want 3", got)
	}
}

func TestFormatPasteSummaryNamesTheTruncation(t *testing.T) {
	plain := formatPasteSummary(3, 2, false)
	if strings.Contains(plain, "忽略") {
		t.Fatalf("an in-range paste claimed truncation: %q", plain)
	}
	cut := formatPasteSummary(3, 2, true)
	if !strings.Contains(cut, tr("（超出网格范围的部分已忽略）")) {
		t.Fatalf("a truncated paste said nothing: %q", cut)
	}
}
