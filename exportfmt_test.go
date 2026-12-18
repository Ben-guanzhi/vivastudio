package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"html"
	"io"
	"strings"
	"testing"
)

// sampleExportResult is a small result with text that needs escaping in every
// format, plus a NULL cell.
func sampleExportResult() *resultView {
	return &resultView{
		Columns: []string{"id", "a<b>&\"'", "body"},
		Rows: [][]string{
			{"1", `Tom & "Jerry" <x>`, "line1\nline2"},
			{"2", NULLMark, "</script>alert('x')"},
		},
	}
}

func TestHTMLExport(t *testing.T) {
	res := sampleExportResult()
	got := string(htmlOf(res))
	for _, want := range []string{
		"<!DOCTYPE html>", `<meta charset="UTF-8">`,
		"<table>", "<thead>", "<tbody>", "<th>", "<td>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("HTML missing %q:\n%s", want, got)
		}
	}
	// Special characters are escaped, including in header text.
	if !strings.Contains(got, html.EscapeString("a<b>&\"'")) {
		t.Error("column header was not HTML-escaped")
	}
	if !strings.Contains(got, html.EscapeString(`Tom & "Jerry" <x>`)) {
		t.Error("cell text was not HTML-escaped")
	}
	// Nothing raw can inject markup.
	if strings.Contains(got, "<x>") || strings.Contains(got, "<script>") {
		t.Error("unescaped markup leaked into HTML")
	}
	// NULL renders as an empty <td>, never the ␀ glyph.
	if strings.Contains(got, NULLMark) {
		t.Error("NULL glyph leaked into HTML")
	}
	if !strings.Contains(got, "<td></td>") {
		t.Error("NULL cell did not become an empty <td>")
	}
	// Well-formed enough for encoding/xml to parse the table fragment.
	frag := got[strings.Index(got, "<table>") : strings.Index(got, "</table>")+len("</table>")]
	if err := xml.Unmarshal([]byte(frag), new(struct {
		XMLName xml.Name `xml:"table"`
	})); err != nil {
		t.Errorf("HTML table is not well-formed XML: %v", err)
	}
}

func TestXMLExport(t *testing.T) {
	res := sampleExportResult()
	got := string(xmlOf(res))
	if !strings.HasPrefix(got, `<?xml version="1.0" encoding="UTF-8"?>`) {
		t.Errorf("XML declaration missing: %q", got[:min(60, len(got))])
	}
	for _, want := range []string{"<rows>", "<row>", `<col name="` + xmlEscapeString("a<b>&\"'") + `">`} {
		if !strings.Contains(got, want) {
			t.Errorf("XML missing %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, xmlEscapeString(`Tom & "Jerry" <x>`)) {
		t.Error("cell text was not XML-escaped")
	}
	if strings.Contains(got, "<script>") || strings.Contains(got, NULLMark) {
		t.Error("unescaped markup or NULL glyph leaked into XML")
	}
	// NULL is an empty element.
	if !strings.Contains(got, `<col name="`+xmlEscapeString("a<b>&\"'")+`"></col>`) {
		t.Error("NULL cell did not become an empty <col>")
	}
	// Well-formed XML with the expected structure.
	var doc struct {
		XMLName xml.Name `xml:"rows"`
		Rows    []struct {
			Cols []struct {
				Name string `xml:"name,attr"`
				Text string `xml:",chardata"`
			} `xml:"col"`
		} `xml:"row"`
	}
	if err := xml.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("XML is not well-formed: %v\n%s", err, got)
	}
	if len(doc.Rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(doc.Rows))
	}
	if doc.Rows[1].Cols[1].Text != "" {
		t.Errorf("NULL cell text = %q, want empty", doc.Rows[1].Cols[1].Text)
	}
}

func TestXLSXExport(t *testing.T) {
	res := sampleExportResult()
	data, err := xlsxOf(res)
	if err != nil {
		t.Fatalf("xlsxOf: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("output is not a valid zip: %v", err)
	}
	entries := make(map[string]bool)
	for _, f := range zr.File {
		entries[f.Name] = true
	}
	for _, want := range []string{
		"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml",
		"xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml",
	} {
		if !entries[want] {
			t.Errorf("XLSX missing required entry %q (have %v)", want, entries)
		}
	}
	// Every part must be well-formed XML.
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		if err := xml.Unmarshal(raw, new(struct {
			XMLName xml.Name
		})); err != nil {
			t.Errorf("part %s is not well-formed XML: %v", f.Name, err)
		}
	}
	// Sheet content: inlineStr cells, escaped text, empty inline string for NULL.
	rc, err := zr.File[4].Open() // xl/worksheets/sheet1.xml
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	s := string(sheet)
	for _, want := range []string{
		`r="A1"`, `t="inlineStr"`, "<is>", "<t>",
		`r="C3"`, // last data cell (row 3, column C)
		xmlEscapeString(`Tom & "Jerry" <x>`),
	} {
		if !strings.Contains(s, want) {
			t.Errorf("sheet XML missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, NULLMark) {
		t.Error("NULL glyph leaked into XLSX sheet")
	}
	var doc struct {
		XMLName xml.Name `xml:"worksheet"`
		Data    struct {
			Rows []struct {
				Cells []struct {
					Ref  string `xml:"r,attr"`
					Type string `xml:"t,attr"`
					Is   struct {
						Text string `xml:"t"`
					} `xml:"is"`
				} `xml:"c"`
			} `xml:"row"`
		} `xml:"sheetData"`
	}
	if err := xml.Unmarshal(sheet, &doc); err != nil {
		t.Fatalf("sheet XML not well-formed: %v\n%s", err, s)
	}
	if len(doc.Data.Rows) != 3 { // header + two data rows
		t.Fatalf("got %d rows, want 3", len(doc.Data.Rows))
	}
	if doc.Data.Rows[2].Cells[1].Is.Text != "" {
		t.Errorf("NULL cell text = %q, want empty", doc.Data.Rows[2].Cells[1].Is.Text)
	}
	for _, c := range doc.Data.Rows[0].Cells {
		if c.Type != "inlineStr" {
			t.Errorf("cell %s type = %q, want inlineStr", c.Ref, c.Type)
		}
	}
}

func TestColumnRef(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want string
	}{
		{1, "A"}, {26, "Z"}, {27, "AA"}, {28, "AB"}, {52, "AZ"},
		{53, "BA"}, {702, "ZZ"}, {703, "AAA"}, {16384, "XFD"},
	} {
		if got := colRef(tc.n); got != tc.want {
			t.Errorf("colRef(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestExportExt(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"csv", "csv"}, {"json", "json"}, {"sql", "sql"}, {"md", "md"},
		{"html", "html"}, {"xml", "xml"}, {"xlsx", "xlsx"},
		{" XLSX ", "xlsx"}, {"unknown", "csv"}, {"", "csv"},
	} {
		if got := exportExt(tc.in); got != tc.want {
			t.Errorf("exportExt(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMultiExportName(t *testing.T) {
	for _, tc := range []struct {
		kind, schema, table, want string
	}{
		{"xlsx", "", "users", "users.xlsx"},
		{"html", "public", "users", "public-users.html"},
		{"xml", "", `a/b\c:d*e?f"g<h>i|j`, "a_b_c_d_e_f_g_h_i_j.xml"},
		{"csv", "sys", `..\orders`, "sys-.._orders.csv"},
		{"sql", "", "", "export.sql"},
	} {
		if got := multiExportName(tc.kind, tc.schema, tc.table); got != tc.want {
			t.Errorf("multiExportName(%q,%q,%q) = %q, want %q",
				tc.kind, tc.schema, tc.table, got, tc.want)
		}
	}
}
