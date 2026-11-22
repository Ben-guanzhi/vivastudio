package main

// er_export_test.go — the ER diagram's SVG export: a complete, standalone
// document that names every entity and draws every relationship.

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func erExportCatalog() []schemaNode {
	return []schemaNode{{
		Name: "app",
		Tables: []tableNode{
			{
				Schema: "app", Name: "users", Type: "table",
				Columns: []dbcore.ColumnInfo{
					{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
					{Name: "email", Type: "TEXT"},
				},
				Foreigns: []dbcore.ForeignKeyInfo{{
					Name: "fk_users_org", Columns: []string{"org_id"}, RefTable: "orgs",
				}},
			},
			{
				Schema: "app", Name: "orgs", Type: "table",
				Columns: []dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}},
			},
		},
	}}
}

func TestERSVGIsAStandaloneDocument(t *testing.T) {
	entities, edges := buildERD(erExportCatalog(), defaultERDOptions())
	svg := erSVG(entities, edges, defaultERSVGOptions())

	if !strings.HasPrefix(svg, "<svg") {
		t.Fatalf("not an SVG document: %.60s", svg)
	}
	if !strings.HasSuffix(strings.TrimSpace(svg), "</svg>") {
		t.Fatal("the document is not closed")
	}
	// The namespace is what makes it a real SVG.
	if !strings.Contains(svg, `xmlns="http://www.w3.org/2000/svg"`) {
		t.Fatal("the SVG namespace is missing")
	}
	// Every entity is named, with its schema when it has one.
	for _, want := range []string{"app.users", "app.orgs", "email", "INTEGER"} {
		if !strings.Contains(svg, want) {
			t.Fatalf("the SVG does not mention %q", want)
		}
	}
	// The relationship is drawn.
	if !strings.Contains(svg, "<path") {
		t.Fatal("no relationship path in the SVG")
	}
}

func TestERSVGIncludesTheTitle(t *testing.T) {
	entities, edges := buildERD(erExportCatalog(), defaultERDOptions())
	svg := erSVG(entities, edges, erSVGOptions{Title: "demo · ER 图"})
	if !strings.Contains(svg, "demo · ER 图") {
		t.Fatal("the title is missing")
	}
	// The title's text is escaped.
	svg = erSVG(entities, edges, erSVGOptions{Title: `a & b`})
	if !strings.Contains(svg, "a &amp; b") {
		t.Fatalf("the title is not escaped: %s", svg)
	}
}

func TestERSVGEscapesTheText(t *testing.T) {
	entities, edges := buildERD(erExportCatalog(), defaultERDOptions())
	entities[0].Name = `weird<name>`
	svg := erSVG(entities, edges, defaultERSVGOptions())
	if !strings.Contains(svg, "weird&lt;name&gt;") {
		t.Fatal("the entity name is not escaped")
	}
	if strings.Contains(svg, "weird<name>") {
		t.Fatal("the raw name leaked into the document")
	}
}

func TestERSVGDrawsEveryRelationship(t *testing.T) {
	entities, edges := buildERD(erExportCatalog(), defaultERDOptions())
	if len(edges) != 1 {
		t.Fatalf("edges = %d", len(edges))
	}
	svg := erSVG(entities, edges, defaultERSVGOptions())
	// One path for the relationship (the header paths are fills, not strokes).
	strokes := strings.Count(svg, `<path d="M `)
	if strokes < 1 {
		t.Fatal("the relationship was not drawn")
	}
}

func TestERSVGSuggestedName(t *testing.T) {
	if got := erSVGSuggestedName("my db"); got != "my db.svg" {
		t.Fatalf("name = %q", got)
	}
	// A name that would confuse the file system is made safe.
	if got := erSVGSuggestedName("a/b:c"); got != "a_b_c.svg" {
		t.Fatalf("name = %q", got)
	}
	// An empty name still proposes something.
	if got := erSVGSuggestedName("  "); got != "er.svg" {
		t.Fatalf("name = %q", got)
	}
}

// The SVG must be well-formed XML: a document a browser or a vector editor
// can open.
func TestERSVGIsWellFormedXML(t *testing.T) {
	entities, edges := buildERD(erExportCatalog(), defaultERDOptions())
	svg := erSVG(entities, edges, erSVGOptions{Title: "demo & <check>"})
	dec := xml.NewDecoder(strings.NewReader(svg))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("the SVG is not well-formed XML: %v\n%s", err, svg)
		}
	}
}
