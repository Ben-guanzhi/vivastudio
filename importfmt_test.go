package main

// importfmt_test.go — the non-CSV import formats. The XLSX round-trip reuses
// the hand-built xlsxOf package; a second, hand-written package covers shared
// strings, rich-text runs and columns past Z. JSON and XML are exercised in
// the shapes the parsers promise, and the extension dispatcher is checked for
// csv/json/xlsx plus the unknown-extension CSV fallback.

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func writeImportTestFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// importTestZip builds a deterministic zip from string parts (sorted by name)
// so tests can hand-write minimal XLSX packages.
func importTestZip(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	names := make([]string, 0, len(parts))
	for name := range parts {
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(parts[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestXLSXImportRoundTrip(t *testing.T) {
	data, err := xlsxOf(&resultView{
		Columns: []string{"id", "name"},
		Rows:    [][]string{{"1", "alpha"}, {"2", "beta"}},
	})
	if err != nil {
		t.Fatalf("xlsxOf: %v", err)
	}
	path := writeImportTestFile(t, "export.xlsx", data)
	rows, headers, err := parseXLSXFile(path)
	if err != nil {
		t.Fatalf("parseXLSXFile: %v", err)
	}
	if want := []string{"id", "name"}; !reflect.DeepEqual(headers, want) {
		t.Fatalf("headers = %v, want %v", headers, want)
	}
	wantRows := [][]string{{"1", "alpha"}, {"2", "beta"}}
	if !reflect.DeepEqual(rows, wantRows) {
		t.Fatalf("rows = %v, want %v", rows, wantRows)
	}
}

func TestXLSXImportSharedStringsAndWideColumns(t *testing.T) {
	shared := `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="3" uniqueCount="3">
<si><t>id</t></si>
<si><t>name</t></si>
<si><r><t>al</t></r><r><t>pha</t></r></si>
</sst>`
	sheet := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<sheetData>
<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="AB1" t="inlineStr"><is><t>far</t></is></c></row>
<row r="2"><c r="A2"><v>1</v></c><c r="B2" t="s"><v>2</v></c><c r="AB2"><v>42</v></c></row>
<row r="3"><c r="A3" t="inlineStr"><is><t>9</t></is></c><c r="B3" t="inlineStr"><is><t>beta</t></is></c></row>
</sheetData>
</worksheet>`
	path := writeImportTestFile(t, "manual.xlsx", importTestZip(t, map[string]string{
		"xl/sharedStrings.xml":     shared,
		"xl/worksheets/sheet1.xml": sheet,
	}))
	rows, headers, err := parseXLSXFile(path)
	if err != nil {
		t.Fatalf("parseXLSXFile: %v", err)
	}
	if len(headers) != 28 {
		t.Fatalf("headers width = %d, want 28 (AB is column 28): %v", len(headers), headers)
	}
	if headers[0] != "id" || headers[1] != "name" || headers[27] != "far" {
		t.Fatalf("headers wrong: %v", headers)
	}
	if len(rows) != 2 || len(rows[0]) != 28 || len(rows[1]) != 28 {
		t.Fatalf("rows shape wrong: %v", rows)
	}
	if rows[0][0] != "1" || rows[0][1] != "alpha" || rows[0][27] != "42" {
		t.Fatalf("first row wrong: %v", rows[0])
	}
	if rows[1][0] != "9" || rows[1][1] != "beta" || rows[1][27] != "" {
		t.Fatalf("second row wrong: %v", rows[1])
	}
}

func TestXLSXImportFallsBackToFirstWorksheet(t *testing.T) {
	sheet := `<worksheet><sheetData>
<row r="1"><c r="A1" t="inlineStr"><is><t>id</t></is></c></row>
<row r="2"><c r="A2"><v>7</v></c></row>
</sheetData></worksheet>`
	path := writeImportTestFile(t, "fallback.xlsx", importTestZip(t, map[string]string{
		"xl/worksheets/sheetA.xml": sheet,
	}))
	rows, headers, err := parseXLSXFile(path)
	if err != nil {
		t.Fatalf("parseXLSXFile: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id"}) || !reflect.DeepEqual(rows, [][]string{{"7"}}) {
		t.Fatalf("fallback sheet wrong: headers=%v rows=%v", headers, rows)
	}
}

func TestXLSXImportRejectsEmptySheet(t *testing.T) {
	path := writeImportTestFile(t, "empty.xlsx", importTestZip(t, map[string]string{
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData></sheetData></worksheet>`,
	}))
	if _, _, err := parseXLSXFile(path); err == nil {
		t.Fatal("an empty worksheet parsed without error")
	}
}

func TestJSONImportObjectArray(t *testing.T) {
	content := `[
		{"a": 1, "b": "x", "n": null},
		{"a": 2.5, "c": {"k": true}},
		{"b": "z", "arr": [1, 2]}
	]`
	path := writeImportTestFile(t, "objects.json", []byte(content))
	rows, headers, err := parseJSONFile(path)
	if err != nil {
		t.Fatalf("parseJSONFile: %v", err)
	}
	wantHeaders := []string{"a", "b", "n", "c", "arr"}
	if !reflect.DeepEqual(headers, wantHeaders) {
		t.Fatalf("headers = %v, want %v", headers, wantHeaders)
	}
	wantRows := [][]string{
		{"1", "x", "", "", ""},
		{"2.5", "", "", `{"k":true}`, ""},
		{"", "z", "", "", "[1,2]"},
	}
	if !reflect.DeepEqual(rows, wantRows) {
		t.Fatalf("rows = %v, want %v", rows, wantRows)
	}
}

func TestJSONImportArrayOfArrays(t *testing.T) {
	path := writeImportTestFile(t, "arrays.json", []byte(`[["id","name"],["1","alpha"],["2"]]`))
	rows, headers, err := parseJSONFile(path)
	if err != nil {
		t.Fatalf("parseJSONFile: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id", "name"}) {
		t.Fatalf("headers = %v", headers)
	}
	if !reflect.DeepEqual(rows, [][]string{{"1", "alpha"}, {"2", ""}}) {
		t.Fatalf("rows = %v", rows)
	}
}

func TestJSONImportRowsWrapper(t *testing.T) {
	path := writeImportTestFile(t, "wrapped.json", []byte(`{"rows": [{"x": 1}, {"y": null}]}`))
	rows, headers, err := parseJSONFile(path)
	if err != nil {
		t.Fatalf("parseJSONFile: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"x", "y"}) {
		t.Fatalf("headers = %v", headers)
	}
	if !reflect.DeepEqual(rows, [][]string{{"1", ""}, {"", ""}}) {
		t.Fatalf("rows = %v", rows)
	}
	// The wrapper also accepts an array of arrays.
	path = writeImportTestFile(t, "wrapped-arrays.json", []byte(`{"rows":[["id"],["5"]]}`))
	rows, headers, err = parseJSONFile(path)
	if err != nil {
		t.Fatalf("parseJSONFile wrapper arrays: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id"}) || !reflect.DeepEqual(rows, [][]string{{"5"}}) {
		t.Fatalf("wrapped arrays wrong: headers=%v rows=%v", headers, rows)
	}
}

func TestJSONImportRejectsEmpty(t *testing.T) {
	for _, content := range []string{`[]`, `{"rows":[]}`} {
		path := writeImportTestFile(t, "empty.json", []byte(content))
		if _, _, err := parseJSONFile(path); err == nil {
			t.Fatalf("empty JSON %s parsed without error", content)
		}
	}
}

func TestXMLImportRowCol(t *testing.T) {
	content := `<data>
		<row><col>id</col><col>name</col></row>
		<row><col>1</col><col>alpha</col></row>
		<row><col>2</col><col>beta</col></row>
	</data>`
	path := writeImportTestFile(t, "rows.xml", []byte(content))
	rows, headers, err := parseXMLFile(path)
	if err != nil {
		t.Fatalf("parseXMLFile: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id", "name"}) {
		t.Fatalf("headers = %v", headers)
	}
	if !reflect.DeepEqual(rows, [][]string{{"1", "alpha"}, {"2", "beta"}}) {
		t.Fatalf("rows = %v", rows)
	}
}

func TestXMLImportRowField(t *testing.T) {
	content := `<records>
		<record><field>id</field><field>name</field></record>
		<record><field>1</field><field>alpha</field></record>
	</records>`
	path := writeImportTestFile(t, "fields.xml", []byte(content))
	rows, headers, err := parseXMLFile(path)
	if err != nil {
		t.Fatalf("parseXMLFile: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id", "name"}) {
		t.Fatalf("headers = %v", headers)
	}
	if !reflect.DeepEqual(rows, [][]string{{"1", "alpha"}}) {
		t.Fatalf("rows = %v", rows)
	}
}

func TestXMLImportNamedColumns(t *testing.T) {
	content := `<rows>
		<row><col name="id">1</col><col name="name">alpha</col><col name="note">x &amp; y</col></row>
		<row><col name="id">2</col><col name="name">beta</col></row>
	</rows>`
	path := writeImportTestFile(t, "named.xml", []byte(content))
	rows, headers, err := parseXMLFile(path)
	if err != nil {
		t.Fatalf("parseXMLFile: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id", "name", "note"}) {
		t.Fatalf("headers = %v", headers)
	}
	if !reflect.DeepEqual(rows, [][]string{{"1", "alpha", "x & y"}, {"2", "beta", ""}}) {
		t.Fatalf("rows = %v", rows)
	}
}

func TestXMLImportLocalNameColumns(t *testing.T) {
	content := `<rows>
		<row><id>1</id><name>alpha</name></row>
		<row><id>2</id><name>beta</name></row>
	</rows>`
	path := writeImportTestFile(t, "locals.xml", []byte(content))
	rows, headers, err := parseXMLFile(path)
	if err != nil {
		t.Fatalf("parseXMLFile: %v", err)
	}
	// Distinct local names are the columns; there is no header row.
	if !reflect.DeepEqual(headers, []string{"id", "name"}) {
		t.Fatalf("headers = %v", headers)
	}
	if !reflect.DeepEqual(rows, [][]string{{"1", "alpha"}, {"2", "beta"}}) {
		t.Fatalf("rows = %v", rows)
	}
}

func TestXMLImportTrTdNestedMarkup(t *testing.T) {
	content := `<table>
		<tr><td>id</td><td>name</td></tr>
		<tr><td><b>1</b></td><td>alpha</td></tr>
	</table>`
	path := writeImportTestFile(t, "table.xml", []byte(content))
	rows, headers, err := parseXMLFile(path)
	if err != nil {
		t.Fatalf("parseXMLFile: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id", "name"}) {
		t.Fatalf("headers = %v", headers)
	}
	if !reflect.DeepEqual(rows, [][]string{{"1", "alpha"}}) {
		t.Fatalf("rows = %v", rows)
	}
}

func TestXMLImportRejectsNoRows(t *testing.T) {
	path := writeImportTestFile(t, "norows.xml", []byte(`<root><other>1</other></root>`))
	if _, _, err := parseXMLFile(path); err == nil {
		t.Fatal("XML with no row elements parsed without error")
	}
}

func TestImportFileDispatch(t *testing.T) {
	// .csv keeps the caller's header choice.
	csvPath := writeImportTestFile(t, "data.csv", []byte("id,name\n1,alpha\n"))
	rows, headers, err := parseImportFile(csvPath, true)
	if err != nil {
		t.Fatalf("dispatch csv: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id", "name"}) || !reflect.DeepEqual(rows, [][]string{{"1", "alpha"}}) {
		t.Fatalf("csv dispatch wrong: headers=%v rows=%v", headers, rows)
	}
	_, headers, err = parseImportFile(csvPath, false)
	if err != nil {
		t.Fatalf("dispatch csv no header: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"col1", "col2"}) {
		t.Fatalf("csv no-header dispatch wrong: %v", headers)
	}

	// .json dispatches to the JSON parser.
	jsonPath := writeImportTestFile(t, "data.json", []byte(`[{"id":1,"name":"alpha"}]`))
	rows, headers, err = parseImportFile(jsonPath, false)
	if err != nil {
		t.Fatalf("dispatch json: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id", "name"}) || !reflect.DeepEqual(rows, [][]string{{"1", "alpha"}}) {
		t.Fatalf("json dispatch wrong: headers=%v rows=%v", headers, rows)
	}

	// .xlsx dispatches to the XLSX parser and ignores the header flag.
	data, err := xlsxOf(&resultView{Columns: []string{"id"}, Rows: [][]string{{"3"}}})
	if err != nil {
		t.Fatalf("xlsxOf: %v", err)
	}
	xlsxPath := writeImportTestFile(t, "DATA.XLSX", data)
	rows, headers, err = parseImportFile(xlsxPath, false)
	if err != nil {
		t.Fatalf("dispatch xlsx: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"id"}) || !reflect.DeepEqual(rows, [][]string{{"3"}}) {
		t.Fatalf("xlsx dispatch wrong: headers=%v rows=%v", headers, rows)
	}

	// An unknown extension falls back to CSV.
	otherPath := writeImportTestFile(t, "data.txt", []byte("a,b\n1,2\n"))
	rows, headers, err = parseImportFile(otherPath, true)
	if err != nil {
		t.Fatalf("dispatch fallback: %v", err)
	}
	if !reflect.DeepEqual(headers, []string{"a", "b"}) || !reflect.DeepEqual(rows, [][]string{{"1", "2"}}) {
		t.Fatalf("fallback dispatch wrong: headers=%v rows=%v", headers, rows)
	}
}
