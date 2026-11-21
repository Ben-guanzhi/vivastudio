package main

// exportfmt.go - pure export-format logic for the additional HTML / XML / XLSX
// formats. It deliberately depends only on the standard library (no app/ui):
// the four pre-existing renderers (csvOf/jsonOf/sqlOf/markdownOf) live in
// history.go and are not redefined here.

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"strconv"
	"strings"
)

// htmlOf renders a result as a complete HTML5 document. NULL cells become
// empty <td>s; every other string is HTML-escaped so cell text cannot inject
// markup into the table.
func htmlOf(res *resultView) []byte {
	var sb strings.Builder
	sb.WriteString("<!DOCTYPE html>\n")
	sb.WriteString("<html lang=\"en\">\n<head>\n")
	sb.WriteString("<meta charset=\"UTF-8\">\n")
	sb.WriteString("<title>Export</title>\n")
	sb.WriteString("</head>\n<body>\n<table>\n<thead>\n<tr>")
	if res != nil {
		for _, col := range res.Columns {
			sb.WriteString("<th>")
			sb.WriteString(html.EscapeString(col))
			sb.WriteString("</th>")
		}
	}
	sb.WriteString("</tr>\n</thead>\n<tbody>\n")
	if res != nil {
		for _, row := range res.Rows {
			sb.WriteString("<tr>")
			for _, cell := range row {
				sb.WriteString("<td>")
				if cell != NULLMark {
					sb.WriteString(html.EscapeString(cell))
				}
				sb.WriteString("</td>")
			}
			sb.WriteString("</tr>\n")
		}
	}
	sb.WriteString("</tbody>\n</table>\n</body>\n</html>\n")
	return []byte(sb.String())
}

// xmlEscapeString is xml.EscapeText's escaping (< > & " ' and control
// whitespace), applied to both element text and attribute values.
func xmlEscapeString(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// xmlOf renders a result as a well-formed XML document: <rows><row><col
// name="...">value</col>...</row></rows>. NULL cells are empty <col> elements;
// column names are escaped as attribute values too.
func xmlOf(res *resultView) []byte {
	var sb strings.Builder
	sb.WriteString(xml.Header)
	sb.WriteString("<rows>\n")
	if res != nil {
		for _, row := range res.Rows {
			sb.WriteString("  <row>\n")
			for j, cell := range row {
				name := ""
				if j < len(res.Columns) {
					name = res.Columns[j]
				}
				fmt.Fprintf(&sb, "    <col name=\"%s\">", xmlEscapeString(name))
				if cell != NULLMark {
					sb.WriteString(xmlEscapeString(cell))
				}
				sb.WriteString("</col>\n")
			}
			sb.WriteString("  </row>\n")
		}
	}
	sb.WriteString("</rows>\n")
	return []byte(sb.String())
}

// colRef converts a 1-based column number to an Excel column reference:
// 1 -> A, 26 -> Z, 27 -> AA, 702 -> ZZ, 703 -> AAA.
func colRef(n int) string {
	if n <= 0 {
		n = 1
	}
	buf := make([]byte, 0, 8)
	for n > 0 {
		n--
		buf = append(buf, byte('A'+n%26))
		n /= 26
	}
	for i, j := 0, len(buf)-1; i < j; i, j = i+1, j-1 {
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf)
}

const (
	xlsxNSContentTypes = "http://schemas.openxmlformats.org/package/2006/content-types"
	xlsxNSRel          = "http://schemas.openxmlformats.org/package/2006/relationships"
	xlsxNSOfficeRel    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	xlsxNSSheet        = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
)

// xEl writes a start tag, runs body, then writes the matching end tag. Using
// EncodeToken pairs (rather than hand-written self-closing strings) keeps the
// XML well-formed for Excel/openpyxl. A nil body produces an empty element.
func xEl(e *xml.Encoder, name xml.Name, attrs []xml.Attr, body func(*xml.Encoder) error) error {
	if err := e.EncodeToken(xml.StartElement{Name: name, Attr: attrs}); err != nil {
		return err
	}
	if body != nil {
		if err := body(e); err != nil {
			return err
		}
	}
	return e.EncodeToken(xml.EndElement{Name: name})
}

func xLeaf(e *xml.Encoder, name xml.Name, attrs []xml.Attr) error {
	return xEl(e, name, attrs, nil)
}

func xText(e *xml.Encoder, name xml.Name, attrs []xml.Attr, text string) error {
	return xEl(e, name, attrs, func(e *xml.Encoder) error {
		return e.EncodeToken(xml.CharData(text))
	})
}

func xAttr(local, value string) xml.Attr {
	return xml.Attr{Name: xml.Name{Local: local}, Value: value}
}

// xlsxPart encodes one package part with an XML declaration.
func xlsxPart(build func(*xml.Encoder) error) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	e := xml.NewEncoder(&buf)
	e.Indent("", "  ")
	if err := build(e); err != nil {
		return nil, err
	}
	if err := e.Flush(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func xlsxContentTypes(e *xml.Encoder) error {
	root := xml.Name{Space: xlsxNSContentTypes, Local: "Types"}
	return xEl(e, root, nil, func(e *xml.Encoder) error {
		for _, d := range []struct{ ext, ct string }{
			{"rels", "application/vnd.openxmlformats-package.relationships+xml"},
			{"xml", "application/xml"},
		} {
			if err := xLeaf(e, xml.Name{Local: "Default"}, []xml.Attr{
				xAttr("Extension", d.ext), xAttr("ContentType", d.ct),
			}); err != nil {
				return err
			}
		}
		for _, o := range []struct{ part, ct string }{
			{"/xl/workbook.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"},
			{"/xl/worksheets/sheet1.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"},
		} {
			if err := xLeaf(e, xml.Name{Local: "Override"}, []xml.Attr{
				xAttr("PartName", o.part), xAttr("ContentType", o.ct),
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func xlsxRootRels(e *xml.Encoder) error {
	root := xml.Name{Space: xlsxNSRel, Local: "Relationships"}
	return xEl(e, root, nil, func(e *xml.Encoder) error {
		return xLeaf(e, xml.Name{Local: "Relationship"}, []xml.Attr{
			xAttr("Id", "rId1"),
			xAttr("Type", xlsxNSOfficeRel+"/officeDocument"),
			xAttr("Target", "xl/workbook.xml"),
		})
	})
}

func xlsxWorkbook(e *xml.Encoder) error {
	root := xml.Name{Space: xlsxNSSheet, Local: "workbook"}
	return xEl(e, root, nil, func(e *xml.Encoder) error {
		return xEl(e, xml.Name{Local: "sheets"}, nil, func(e *xml.Encoder) error {
			return xLeaf(e, xml.Name{Local: "sheet"}, []xml.Attr{
				xAttr("name", "Sheet1"),
				xAttr("sheetId", "1"),
				{Name: xml.Name{Space: xlsxNSOfficeRel, Local: "id"}, Value: "rId1"},
			})
		})
	})
}

func xlsxWorkbookRels(e *xml.Encoder) error {
	root := xml.Name{Space: xlsxNSRel, Local: "Relationships"}
	return xEl(e, root, nil, func(e *xml.Encoder) error {
		return xLeaf(e, xml.Name{Local: "Relationship"}, []xml.Attr{
			xAttr("Id", "rId1"),
			xAttr("Type", xlsxNSOfficeRel+"/worksheet"),
			xAttr("Target", "worksheets/sheet1.xml"),
		})
	})
}

func xlsxSheet(e *xml.Encoder, res *resultView) error {
	root := xml.Name{Space: xlsxNSSheet, Local: "worksheet"}
	return xEl(e, root, nil, func(e *xml.Encoder) error {
		return xEl(e, xml.Name{Local: "sheetData"}, nil, func(e *xml.Encoder) error {
			// Row 1 is the header; data starts at row 2.
			writeRow := func(rowNum int, cells []string) error {
				return xEl(e, xml.Name{Local: "row"}, []xml.Attr{
					xAttr("r", strconv.Itoa(rowNum)),
				}, func(e *xml.Encoder) error {
					for j, cell := range cells {
						ref := colRef(j+1) + strconv.Itoa(rowNum)
						if err := xEl(e, xml.Name{Local: "c"}, []xml.Attr{
							xAttr("r", ref), xAttr("t", "inlineStr"),
						}, func(e *xml.Encoder) error {
							return xEl(e, xml.Name{Local: "is"}, nil, func(e *xml.Encoder) error {
								// NULL becomes an empty inline string, never the ␀ glyph.
								text := cell
								if text == NULLMark {
									text = ""
								}
								return xText(e, xml.Name{Local: "t"}, nil, text)
							})
						}); err != nil {
							return err
						}
					}
					return nil
				})
			}
			header := []string(nil)
			if res != nil {
				header = res.Columns
			}
			if err := writeRow(1, header); err != nil {
				return err
			}
			if res == nil {
				return nil
			}
			for i, row := range res.Rows {
				if err := writeRow(i+2, row); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// xlsxOf builds a minimal, valid XLSX package by hand: a zip holding the five
// required OOXML parts, with every cell stored as an inline string.
func xlsxOf(res *resultView) ([]byte, error) {
	parts := []struct {
		name  string
		build func(*xml.Encoder) error
	}{
		{"[Content_Types].xml", xlsxContentTypes},
		{"_rels/.rels", xlsxRootRels},
		{"xl/workbook.xml", xlsxWorkbook},
		{"xl/_rels/workbook.xml.rels", xlsxWorkbookRels},
		{"xl/worksheets/sheet1.xml", func(e *xml.Encoder) error { return xlsxSheet(e, res) }},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, p := range parts {
		data, err := xlsxPart(p.build)
		if err != nil {
			return nil, err
		}
		w, err := zw.Create(p.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// exportExt maps an export kind to its file extension (no leading dot).
// Unknown kinds fall back to csv.
func exportExt(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "csv":
		return "csv"
	case "json":
		return "json"
	case "sql":
		return "sql"
	case "md":
		return "md"
	case "html":
		return "html"
	case "xml":
		return "xml"
	case "xlsx":
		return "xlsx"
	default:
		return "csv"
	}
}

// sanitizeExportName replaces path separators, Windows-forbidden filename
// characters and control characters with underscores, and trims leading or
// trailing dots/spaces.
func sanitizeExportName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`\/:*?"<>|`, r) {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), " .")
}

// multiExportName suggests a filename for a multi-table export: <table>.<ext>,
// or <schema>-<table>.<ext> when a schema is present. Illegal filename
// characters are scrubbed first.
func multiExportName(kind, schema, table string) string {
	base := table
	if strings.TrimSpace(schema) != "" {
		base = strings.TrimSpace(schema) + "-" + table
	}
	base = sanitizeExportName(base)
	if base == "" {
		base = "export"
	}
	return base + "." + exportExt(kind)
}
