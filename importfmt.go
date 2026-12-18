package main

// importfmt.go - pure import-format logic for the formats beyond CSV:
// XLSX (archive/zip + encoding/xml), JSON, XML, and the extension dispatcher
// the import effect calls.
//
// All three parsers share parseCSVFile's contract: headers are the names the
// target table gets, rows are the data, ragged rows are padded to one width,
// and an empty source is an error rather than an empty table. XLSX/JSON/XML
// bring their own column names, so the caller's header flag only applies to
// CSV (and to unknown extensions, which fall back to CSV).

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// parseImportFile dispatches on the file extension: xlsx/xlsm, json and xml
// get their own parser; everything else (including csv and unknown
// extensions) is read as CSV with the caller's header choice.
func parseImportFile(path string, header bool) (rows [][]string, headers []string, err error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".xlsx", ".xlsm":
		return parseXLSXFile(path)
	case ".json":
		return parseJSONFile(path)
	case ".xml":
		return parseXMLFile(path)
	default:
		return parseCSVFile(path, header)
	}
}

// ---- XLSX ----

// parseXLSXFile reads the first worksheet of an XLSX package. Shared strings
// live in a side part, so they are loaded first and every t="s" cell is
// resolved through that table. Cells are placed by their A1/AB12 reference,
// which keeps sparse sheets (gaps, blank cells) and columns past Z intact.
func parseXLSXFile(path string) (rows [][]string, headers []string, err error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, nil, fmt.Errorf("XLSX 解析失败：%w", err)
	}
	defer zr.Close()

	var shared []string
	sheetPart := ""
	var fallback []string
	for _, f := range zr.File {
		lower := strings.ToLower(f.Name)
		if lower == "xl/sharedstrings.xml" {
			data, rerr := readZipEntry(f)
			if rerr != nil {
				return nil, nil, fmt.Errorf("XLSX 解析失败：%w", rerr)
			}
			shared, rerr = parseXLSXSharedStrings(data)
			if rerr != nil {
				return nil, nil, fmt.Errorf("XLSX 解析失败：%w", rerr)
			}
			continue
		}
		if lower == "xl/worksheets/sheet1.xml" {
			sheetPart = f.Name
			continue
		}
		if strings.HasPrefix(lower, "xl/worksheets/") && strings.HasSuffix(lower, ".xml") {
			fallback = append(fallback, f.Name)
		}
	}
	if sheetPart == "" {
		if len(fallback) == 0 {
			return nil, nil, errors.New("XLSX 中没有 worksheet")
		}
		sort.Strings(fallback)
		sheetPart = fallback[0]
	}
	var sheetData []byte
	for _, f := range zr.File {
		if f.Name == sheetPart {
			data, rerr := readZipEntry(f)
			if rerr != nil {
				return nil, nil, fmt.Errorf("XLSX 解析失败：%w", rerr)
			}
			sheetData = data
			break
		}
	}
	if sheetData == nil {
		return nil, nil, errors.New("XLSX 中没有 worksheet")
	}
	grid, err := parseXLSXSheet(sheetData, shared)
	if err != nil {
		return nil, nil, err
	}
	headers = grid[0]
	if len(grid) > 1 {
		rows = append(rows, grid[1:]...)
	}
	return rows, headers, nil
}

func readZipEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// parseXLSXSharedStrings collects every <si> item, joining the <t> runs of a
// rich string. Phonetic (<rPh>) text is not part of the cell value.
func parseXLSXSharedStrings(data []byte) ([]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out []string
	var cur strings.Builder
	inSI, inT := false, false
	phonetic := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("sharedStrings 解析失败：%w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				if inSI {
					inT = true
				}
			case "rPh":
				if inSI {
					phonetic++
				}
			}
		case xml.CharData:
			if inSI && inT && phonetic == 0 {
				cur.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "rPh":
				if phonetic > 0 {
					phonetic--
				}
			case "si":
				out = append(out, cur.String())
				inSI = false
				inT = false
			}
		}
	}
	return out, nil
}

// parseXLSXSheet builds the sheet grid. Cells are stored by column index (the
// ref's letters converted to a 1-based number) and rows by their r attribute,
// so a missing cell is a real "" gap instead of shifting later cells left.
func parseXLSXSheet(data []byte, shared []string) ([][]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	rowsByNum := make(map[int][]string)
	width := 0
	nextRow := 0

	var (
		inRow      bool
		rowNum     int
		rowCells   map[int]string
		rowLastCol int
		inCell     bool
		cellCol    int
		cellType   string
		inV, inIS  bool
		inT        bool
		vBuf       strings.Builder
		isBuf      strings.Builder
	)

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("worksheet 解析失败：%w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				inRow = true
				rowCells = make(map[int]string)
				rowLastCol = 0
				rowNum = 0
				if raw := xlsxAttr(t, "r"); raw != "" {
					if n, perr := strconv.Atoi(strings.TrimSpace(raw)); perr == nil && n > 0 {
						rowNum = n
					}
				}
				if rowNum <= 0 {
					rowNum = nextRow + 1
				}
				if rowNum > nextRow {
					nextRow = rowNum
				}
			case "c":
				if !inRow {
					continue
				}
				inCell = true
				cellType = strings.TrimSpace(xlsxAttr(t, "t"))
				cellCol = xlsxColumnIndex(xlsxAttr(t, "r"))
				if cellCol <= 0 {
					cellCol = rowLastCol + 1
				}
				rowLastCol = cellCol
				inV, inIS, inT = false, false, false
				vBuf.Reset()
				isBuf.Reset()
			case "v":
				if inCell {
					inV = true
				}
			case "is":
				if inCell {
					inIS = true
				}
			case "t":
				if inCell && inIS {
					inT = true
				}
			}
		case xml.CharData:
			if inCell {
				if inV {
					vBuf.Write(t)
				}
				if inIS && inT {
					isBuf.Write(t)
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "t":
				inT = false
			case "is":
				inIS = false
			case "c":
				if inCell {
					rowCells[cellCol] = xlsxCellText(cellType, vBuf.String(), isBuf.String(), shared)
					inCell = false
				}
			case "row":
				if inRow {
					if len(rowCells) > 0 {
						rowWidth := 0
						for col := range rowCells {
							if col > rowWidth {
								rowWidth = col
							}
						}
						cells := make([]string, rowWidth)
						for col, val := range rowCells {
							if col >= 1 && col <= rowWidth {
								cells[col-1] = val
							}
						}
						rowsByNum[rowNum] = cells
						if rowWidth > width {
							width = rowWidth
						}
					}
					inRow = false
				}
			}
		}
	}
	if len(rowsByNum) == 0 {
		return nil, errors.New("XLSX 工作表是空的")
	}
	nums := make([]int, 0, len(rowsByNum))
	for n := range rowsByNum {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	grid := make([][]string, 0, len(nums))
	for _, n := range nums {
		grid = append(grid, padRow(rowsByNum[n], width))
	}
	return grid, nil
}

// xlsxAttr looks up an unqualified start-element attribute by local name.
func xlsxAttr(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if strings.EqualFold(a.Name.Local, local) {
			return a.Value
		}
	}
	return ""
}

// xlsxColumnIndex converts the letters of an A1-style ref to a 1-based column
// number: A -> 1, Z -> 26, AA -> 27, AB -> 28. It stops at the first
// non-letter, which is the row digits. A ref with no letters (or no ref at
// all) returns 0 so the caller can fall back to the previous column + 1.
func xlsxColumnIndex(ref string) int {
	col := 0
	found := false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		switch {
		case ch >= 'A' && ch <= 'Z':
			col = col*26 + int(ch-'A') + 1
			found = true
		case ch >= 'a' && ch <= 'z':
			col = col*26 + int(ch-'a') + 1
			found = true
		default:
			if found {
				return col
			}
			return 0
		}
	}
	if !found {
		return 0
	}
	return col
}

// xlsxCellText resolves one cell's display text from its type: shared string
// index, inline rich-text runs, or the raw <v> text (numbers, booleans and
// formula results all land there).
func xlsxCellText(cellType, value, inline string, shared []string) string {
	switch cellType {
	case "s":
		if idx, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && idx >= 0 && idx < len(shared) {
			return shared[idx]
		}
		return ""
	case "inlineStr":
		return inline
	default:
		return value
	}
}

// ---- JSON ----

// orderedJSONObject decodes one JSON object while remembering key order.
// encoding/json's map decoding loses the file's order, and the import's column
// order is defined by first appearance.
type orderedJSONObject struct {
	keys []string
	vals map[string]any
}

func (o *orderedJSONObject) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return errors.New("期望 JSON 对象")
	}
	o.keys = nil
	o.vals = make(map[string]any)
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := tok.(string)
		if !ok {
			return errors.New("期望 JSON 键")
		}
		var val any
		if err := dec.Decode(&val); err != nil {
			return err
		}
		if _, seen := o.vals[key]; !seen {
			o.keys = append(o.keys, key)
		}
		o.vals[key] = val
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	return nil
}

// parseJSONFile accepts an array of objects, an array of arrays (first row =
// headers), or an object wrapping such an array in its "rows" field.
func parseJSONFile(path string) (rows [][]string, headers []string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil, errors.New("JSON 文件是空的")
	}
	var root json.RawMessage
	if uerr := json.Unmarshal(data, &root); uerr != nil {
		return nil, nil, fmt.Errorf("JSON 解析失败：%w", uerr)
	}
	root = bytes.TrimSpace(root)
	if len(root) == 0 {
		return nil, nil, errors.New("JSON 文件是空的")
	}
	switch root[0] {
	case '[':
		return parseJSONRows(root)
	case '{':
		var wrapper orderedJSONObject
		if uerr := json.Unmarshal(root, &wrapper); uerr != nil {
			return nil, nil, fmt.Errorf("JSON 解析失败：%w", uerr)
		}
		val, ok := wrapper.vals["rows"]
		if !ok {
			return nil, nil, errors.New(`JSON 对象缺少 "rows" 字段`)
		}
		raw, merr := json.Marshal(val)
		if merr != nil {
			return nil, nil, fmt.Errorf("JSON 解析失败：%w", merr)
		}
		return parseJSONRows(bytes.TrimSpace(raw))
	default:
		return nil, nil, errors.New("JSON 根节点必须是数组或含 rows 的对象")
	}
}

func parseJSONRows(raw []byte) (rows [][]string, headers []string, err error) {
	var elems []json.RawMessage
	if uerr := json.Unmarshal(raw, &elems); uerr != nil {
		return nil, nil, fmt.Errorf("JSON 数组解析失败：%w", uerr)
	}
	if len(elems) == 0 {
		return nil, nil, errors.New("JSON 数组是空的")
	}
	first := bytes.TrimSpace(elems[0])
	if len(first) == 0 {
		return nil, nil, errors.New("JSON 数组元素是空的")
	}
	switch first[0] {
	case '{':
		return parseJSONObjectRows(elems)
	case '[':
		return parseJSONArrayRows(elems)
	default:
		return nil, nil, errors.New("JSON 数组元素必须是对象或数组")
	}
}

// parseJSONObjectRows turns [{"a":1,"b":"x"}, ...] into a table. Keys are
// columns in first-appearance order; an object that appears later can add a
// column at the end, and missing keys stay "".
func parseJSONObjectRows(elems []json.RawMessage) (rows [][]string, headers []string, err error) {
	index := make(map[string]int)
	objs := make([]*orderedJSONObject, 0, len(elems))
	for _, raw := range elems {
		obj := &orderedJSONObject{}
		if uerr := json.Unmarshal(raw, obj); uerr != nil {
			return nil, nil, fmt.Errorf("JSON 对象解析失败：%w", uerr)
		}
		for _, key := range obj.keys {
			if _, ok := index[key]; !ok {
				index[key] = len(headers)
				headers = append(headers, key)
			}
		}
		objs = append(objs, obj)
	}
	if len(headers) == 0 {
		return nil, nil, errors.New("JSON 对象没有字段")
	}
	for _, obj := range objs {
		row := make([]string, len(headers))
		for _, key := range obj.keys {
			row[index[key]] = jsonCellText(obj.vals[key])
		}
		rows = append(rows, row)
	}
	return rows, headers, nil
}

// parseJSONArrayRows turns [["a","b"],["1","2"]] into headers + data, padding
// short rows to the widest one just like CSV.
func parseJSONArrayRows(elems []json.RawMessage) (rows [][]string, headers []string, err error) {
	grid := make([][]string, 0, len(elems))
	width := 0
	for _, raw := range elems {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var vals []any
		if uerr := dec.Decode(&vals); uerr != nil {
			return nil, nil, fmt.Errorf("JSON 数组行解析失败：%w", uerr)
		}
		row := make([]string, len(vals))
		for i, v := range vals {
			row[i] = jsonCellText(v)
		}
		if len(row) > width {
			width = len(row)
		}
		grid = append(grid, row)
	}
	if width == 0 {
		return nil, nil, errors.New("JSON 数组没有列")
	}
	headers = padRow(grid[0], width)
	for _, row := range grid[1:] {
		rows = append(rows, padRow(row, width))
	}
	return rows, headers, nil
}

// jsonCellText renders one JSON value as a cell string: null is empty, strings
// are themselves, numbers use strconv, and nested objects/arrays are kept as
// compact JSON text so no data silently disappears.
func jsonCellText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return jsonNumberText(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.RawMessage:
		return compactJSONText(v)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(raw)
	}
}

func jsonNumberText(n json.Number) string {
	s := n.String()
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return strconv.FormatInt(i, 10)
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return s
}

func compactJSONText(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}

// ---- XML ----

type xmlImportCell struct {
	name     string
	text     string
	explicit bool // the cell element carried a name="..." attribute
}

type xmlImportRow struct {
	cells []xmlImportCell
}

// parseXMLFile streams any XML whose row elements are named row, record or
// tr. Each row's direct children are the cells; the cell text is all of its
// character data (nested markup included).
//
// Two shapes are recognised:
//   - Generic cell tags (<col>, <field>, <td>) with no name attribute: the
//     first row is the header row, exactly like CSV.
//   - Named columns (<col name="a">, or cells whose own local name is the
//     column name such as <row><id>1</id></row>): headers are the names in
//     first-appearance order and every row (the first included) is data.
func parseXMLFile(path string) (rows [][]string, headers []string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil, errors.New("XML 文件是空的")
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var records []xmlImportRow

	depth := 0
	inRow := false
	rowDepth := 0
	inCell := false
	cellDepth := 0
	cellName := ""
	cellExplicit := false
	var curCells []xmlImportCell
	var cellText strings.Builder

	for {
		tok, derr := dec.Token()
		if derr == io.EOF {
			break
		}
		if derr != nil {
			return nil, nil, fmt.Errorf("XML 解析失败：%w", derr)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if !inRow && isXMLRowElement(t.Name.Local) {
				inRow = true
				rowDepth = depth
				curCells = nil
				continue
			}
			if inRow && !inCell && depth == rowDepth+1 {
				inCell = true
				cellDepth = depth
				cellName, cellExplicit = xmlCellIdentity(t)
				cellText.Reset()
			}
		case xml.CharData:
			if inCell {
				cellText.Write(t)
			}
		case xml.EndElement:
			if inCell && depth == cellDepth {
				curCells = append(curCells, xmlImportCell{
					name:     cellName,
					text:     strings.TrimSpace(cellText.String()),
					explicit: cellExplicit,
				})
				inCell = false
			}
			if inRow && depth == rowDepth {
				if len(curCells) > 0 {
					records = append(records, xmlImportRow{cells: curCells})
				}
				inRow = false
				curCells = nil
			}
			depth--
		}
	}
	if len(records) == 0 {
		return nil, nil, errors.New("XML 中没有 row/record/tr 行")
	}

	if xmlUsesColumnNames(records) {
		return xmlNameAlignedRows(records)
	}

	// Header-row mode: first row's texts name the columns.
	width := 0
	for _, r := range records {
		if len(r.cells) > width {
			width = len(r.cells)
		}
	}
	headers = make([]string, width)
	for i := 0; i < width; i++ {
		if i < len(records[0].cells) {
			headers[i] = records[0].cells[i].text
		}
	}
	for _, r := range records[1:] {
		row := make([]string, width)
		for i, c := range r.cells {
			if i < width {
				row[i] = c.text
			}
		}
		rows = append(rows, row)
	}
	return rows, headers, nil
}

func isXMLRowElement(name string) bool {
	return strings.EqualFold(name, "row") ||
		strings.EqualFold(name, "record") ||
		strings.EqualFold(name, "tr")
}

func isXMLGenericCell(name string) bool {
	switch strings.ToLower(name) {
	case "col", "column", "field", "td", "cell", "value":
		return true
	}
	return false
}

// xmlCellIdentity reports the column name for one cell element: a non-empty
// name attribute wins, otherwise the element's own local name is the name.
func xmlCellIdentity(se xml.StartElement) (string, bool) {
	for _, a := range se.Attr {
		if strings.EqualFold(a.Name.Local, "name") {
			if v := strings.TrimSpace(a.Value); v != "" {
				return v, true
			}
		}
	}
	return se.Name.Local, false
}

// xmlUsesColumnNames decides which of the two XML shapes applies. A name
// attribute anywhere means names are authoritative; otherwise, generic tag
// names (col/field/td) mean the file is a header-row table, while distinct
// local names (id, name, ...) are themselves the column names.
func xmlUsesColumnNames(records []xmlImportRow) bool {
	generic := true
	for _, r := range records {
		for _, c := range r.cells {
			if c.explicit {
				return true
			}
			if !isXMLGenericCell(c.name) {
				generic = false
			}
		}
	}
	return !generic
}

// xmlNameAlignedRows emits headers in first-appearance order and places each
// row's cell under its name, so rows may omit or reorder columns safely.
func xmlNameAlignedRows(records []xmlImportRow) (rows [][]string, headers []string, err error) {
	index := make(map[string]int)
	for _, r := range records {
		for _, c := range r.cells {
			if _, ok := index[c.name]; !ok {
				index[c.name] = len(headers)
				headers = append(headers, c.name)
			}
		}
	}
	if len(headers) == 0 {
		return nil, nil, errors.New("XML 行没有列")
	}
	for _, r := range records {
		row := make([]string, len(headers))
		for _, c := range r.cells {
			row[index[c.name]] = c.text
		}
		rows = append(rows, row)
	}
	return rows, headers, nil
}
