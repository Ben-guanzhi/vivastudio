package main

// blobhex_test.go — the hex dump is a classic 16-column layout, and viewOf
// keeps BLOB bytes alongside the text so the viewer can show them.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestHexDumpLayout(t *testing.T) {
	// 17 bytes: one full 16-byte line plus one byte on the next line.
	data := []byte("Hello, World!\x00\xff\x41\x42")
	got := hexDump(data)
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("a 16-byte dump should be 2 lines, got %d:\n%s", len(lines), got)
	}
	// Every byte appears as a hex pair; the ASCII column shows printable
	// bytes and a dot for the non-printable ones.
	for _, pair := range []string{"48", "65", "6c", "2c", "21", "00", "ff", "41"} {
		if !strings.Contains(lines[0], pair) {
			t.Fatalf("hex pair %q missing from %q", pair, lines[0])
		}
	}
	if !strings.HasSuffix(lines[0], "|Hello, World!..A|") {
		t.Fatalf("ASCII column wrong: %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "00000010") || !strings.Contains(lines[1], "42") {
		t.Fatalf("second line wrong: %q", lines[1])
	}
}

func TestHexDumpEmptyAndShort(t *testing.T) {
	if hexDump(nil) != "" {
		t.Fatal("an empty blob dumped something")
	}
	got := hexDump([]byte{0x41})
	if strings.Contains(got, "\n") {
		t.Fatalf("a one-byte dump should not have a trailing newline: %q", got)
	}
}

func TestViewOfKeepsBlobBytes(t *testing.T) {
	res := &dbcore.QueryResult{
		Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "payload"}},
		Rows: [][]dbcore.Value{
			{{Kind: dbcore.ValInt, I: 1}, {Kind: dbcore.ValBlob, B: []byte{0xde, 0xad, 0xbe, 0xef}}},
		},
	}
	view := viewOf(res)
	if len(view.Rows) != 1 {
		t.Fatalf("rows = %d", len(view.Rows))
	}
	b, ok := blobAt(view, 0, 1)
	if !ok || len(b) != 4 || b[0] != 0xde {
		t.Fatalf("blob = %v, ok=%v", b, ok)
	}
	if _, ok := blobAt(view, 0, 0); ok {
		t.Fatal("an integer cell reported a blob")
	}
	if _, ok := blobAt(view, 1, 1); ok {
		t.Fatal("an out-of-range row reported a blob")
	}
	// The copy is independent of the result: mutating one must not change
	// the other.
	res.Rows[0][1].B[0] = 0x00
	if b[0] != 0xde {
		t.Fatal("viewOf kept a reference into the result instead of a copy")
	}
}

func TestBlobHexOrTextFallsBackHonestly(t *testing.T) {
	view := &resultView{Rows: [][]string{{"<blob 10 bytes>"}}, Blobs: map[int][]byte{}}
	body, isHex := blobHexOrText(view, 0, 0, view.Rows[0][0])
	if isHex || body != "<blob 10 bytes>" {
		t.Fatalf("fallback = %q, hex=%v", body, isHex)
	}
	body, isHex = blobHexOrText(&resultView{Blobs: map[int][]byte{0: {0x41}}}, 0, 0, "text")
	if !isHex || !strings.Contains(body, "1 字节") || !strings.Contains(body, "41") {
		t.Fatalf("hex body = %q", body)
	}
}
