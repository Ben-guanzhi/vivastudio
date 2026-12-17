package main

// gridpaste_test.go — TSV paste parsing and the UPDATE each pasted cell
// becomes. The highlight is on safety: an oversized block is bounded before
// any write, and a row with no key produces no statement.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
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
	stmt, ok := pasteUpdate("users", "order", "id", "O'Brien", "1' OR '1'='1", "")
	if !ok {
		t.Fatal("no statement")
	}
	// Both the value and the key are BOUND parameters (铁律二): the executed
	// text carries no user bytes at all, so no escaping can be got wrong. The
	// identifier from the catalog is quoted, so a reserved word is safe.
	if stmt.SQL != `UPDATE "users" SET "order" = ?`+"\n"+`WHERE "id" = ?` {
		t.Fatalf("template not parameterized: %s", stmt.SQL)
	}
	if len(stmt.Args) != 2 || stmt.Args[0].S != "O'Brien" || stmt.Args[1].S != "1' OR '1'='1" {
		t.Fatalf("args not bound verbatim: %+v", stmt.Args)
	}
	// The review form still reads like escaped SQL.
	if !strings.Contains(stmt.display(), `'O''Brien'`) {
		t.Fatalf("display not escaped: %s", stmt.display())
	}
}

func TestPasteUpdateBackslashStaysData(t *testing.T) {
	// The specific hole the literal path had: a value ending in a backslash
	// escapes the closing quote on MySQL (default sql_mode) and can merge the
	// following statement. A bound value cannot.
	stmt, ok := pasteUpdate("t", "c", "id", `ends with backslash\`, "7", "")
	if !ok {
		t.Fatal("no statement")
	}
	if strings.Contains(stmt.SQL, "backslash") {
		t.Fatalf("value leaked into the executed text: %s", stmt.SQL)
	}
	if stmt.Args[0].S != `ends with backslash\` {
		t.Fatalf("value altered: %q", stmt.Args[0].S)
	}
}

func TestPasteUpdateRefusesMissingNames(t *testing.T) {
	for _, tc := range [][3]string{{"", "c", "id"}, {"t", "", "id"}, {"t", "c", ""}} {
		if _, ok := pasteUpdate(tc[0], tc[1], tc[2], "v", "k", ""); ok {
			t.Fatalf("a missing name was accepted: %v", tc)
		}
	}
}

func TestPasteUpdateKeepsTheNullMark(t *testing.T) {
	stmt, _ := pasteUpdate("t", "c", "id", NULLMark, "1", "")
	if stmt.Args[0].Kind != dbcore.ValNull {
		t.Fatalf("the NULL mark did not bind NULL: %+v", stmt.Args[0])
	}
	if !strings.Contains(stmt.display(), "= NULL") {
		t.Fatalf("the NULL mark is not shown as NULL: %s", stmt.display())
	}
}

// TestPasteUpdateQuotesForTheEngine pins the executed statement's identifier
// style, which is not cosmetic: this text is what the server parses. Verified on
// live servers — MySQL 8.4 rejected UPDATE "zz_p" SET "a" = 'v' WHERE "id" = 1
// with ERROR 1064 (without ANSI_QUOTES a double-quoted name reads as a string,
// so the paste failed on every MySQL connection), and SQL Server 2022 rejected
// "order" with QUOTED_IDENTIFIER OFF, which is sqlcmd's own default.
func TestPasteUpdateQuotesForTheEngine(t *testing.T) {
	cases := []struct {
		dialect string
		want    string
	}{
		{"mysql", "UPDATE `users` SET `order` = ?\nWHERE `id` = ?"},
		{"mariadb", "UPDATE `users` SET `order` = ?\nWHERE `id` = ?"},
		{"mssql", "UPDATE [users] SET [order] = ?\nWHERE [id] = ?"},
		{"postgres", "UPDATE \"users\" SET \"order\" = ?\nWHERE \"id\" = ?"},
		{"oracle", "UPDATE \"users\" SET \"order\" = ?\nWHERE \"id\" = ?"},
		{builtInKind, "UPDATE \"users\" SET \"order\" = ?\nWHERE \"id\" = ?"},
		// No connection to ask (a hand-built statement): the ANSI spelling,
		// which is what the built-in engine wants.
		{"", "UPDATE \"users\" SET \"order\" = ?\nWHERE \"id\" = ?"},
	}
	for _, c := range cases {
		stmt, ok := pasteUpdate("users", "order", "id", "v", "1", c.dialect)
		if !ok {
			t.Fatalf("%q: refused", c.dialect)
		}
		if stmt.SQL != c.want {
			t.Fatalf("%q template = %q, want %q", c.dialect, stmt.SQL, c.want)
		}
	}
}

// TestPasteUpdateExecutesAgainstTheEngine runs the built statement through a
// real database, so the assertion is on execution rather than on a string.
func TestPasteUpdateExecutesAgainstTheEngine(t *testing.T) {
	conn, ctx := boundLiveConn(t)
	stmt, ok := pasteUpdate("users", "name", "id", `it's \ done`, "1", conn.dialectName())
	if !ok {
		t.Fatal("refused")
	}
	if _, err := conn.execOneArgs(ctx, stmt.SQL, stmt.Args...); err != nil {
		t.Fatalf("the built-in engine could not run its own form: %v\n%s", err, stmt.SQL)
	}
	view, err := conn.execOne(ctx, "SELECT name FROM users WHERE id = 1")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if view.Rows[0][0] != `it's \ done` {
		t.Fatalf("value not verbatim: %q", view.Rows[0][0])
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
