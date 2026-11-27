package main

// planxml_test.go — SQL Server's SHOWPLAN_XML normalization: a standard
// SHOWPLAN_XML document becomes the same planNode tree the JSON and rows
// paths produce, with relations and operations as children.

import (
	"strings"
	"testing"
)

// explainXML fixture: a typical SHOWPLAN_XML payload for an UPDATE. The
// structure is the stable part across SQL Server versions.
func explainXMLFixture() string {
	return `<?xml version="1.0" encoding="utf-8"?>
<show_plan id="plan_id_7" statements="UPDATE t SET a=1">
  <plan id="plan_id_7" plan_type="Plan" database="db" cost="10.25" rows="3">
    <relation object_schema="db" object_id="t" name="t" aliases="t" tags="first" lateral="false" />
    <operation operator_type="Update" operation_name="Update">
      <config rows_in_execution_plan="3" options="include all rows affected"/>
    </operation>
  </plan>
</show_plan>`
}

func TestParsePlanXMLTurnsSHOWPLANXMLIntoTree(t *testing.T) {
	root, err := parsePlanXML(explainXMLFixture())
	if err != nil {
		t.Fatalf("parse XML plan: %v", err)
	}
	if root == nil {
		t.Fatal("parsePlanXML returned nil")
	}
	if root.Kind != "UPDATE t SET a=1" || root.Cost != 10.25 || root.Rows != 3 {
		t.Fatalf("XML root wrong: %+v", root)
	}
	if !strings.Contains(root.Name, "UPDATE t SET a=1") {
		t.Fatalf("XML name = %q, want the statement text", root.Name)
	}
	if len(root.Children) != 2 {
		t.Fatalf("XML children = %d, want relation + operation", len(root.Children))
	}
	if root.Children[0].Kind != "table" || root.Children[0].Name != "t" {
		t.Fatalf("XML relation wrong: %+v", root.Children[0])
	}
	if !strings.Contains(root.Children[0].Detail, "tags=first") {
		t.Fatalf("XML relation detail missing tag: %q", root.Children[0].Detail)
	}
	if root.Children[0].Detail == "tags=first" {
		t.Fatalf("relation detail should carry schema/name/aliases too: %q", root.Children[0].Detail)
	}
	op := root.Children[1]
	if op.Kind != "Update" || op.Name != "Update" {
		t.Fatalf("XML operation wrong: %+v", op)
	}
	if !strings.Contains(op.Detail, "estimated_rows=3") {
		t.Fatalf("XML operation detail missing estimate: %q", op.Detail)
	}
}

func TestParsePlanXMLPreservesLazyAndAliasNames(t *testing.T) {
	raw := explainXMLFixture()
	raw = strings.Replace(raw, `name="t"`, `name="t_user" aliases="t"`, 1)
	raw = strings.Replace(raw, `lateral="false"`, `lateral="true"`, 1)
	root, err := parsePlanXML(raw)
	if err != nil {
		t.Fatal(err)
	}
	rel := root.Children[0]
	if rel.Name != "t_user" {
		t.Fatalf("relation name = %q, want t_user (id fallback)", rel.Name)
	}
	if rel.Kind != "lateral join" {
		t.Fatalf("relation kind = %q, want lateral join", rel.Kind)
	}
	if !strings.Contains(rel.Detail, "aliases=t") {
		t.Fatalf("relation detail missing aliases: %q", rel.Detail)
	}
}

func TestParsePlanXMLErrors(t *testing.T) {
	for _, raw := range []string{
		``,
		`<not a plan>`,
		`<show_plan><plan/></show_plan>`, // no relation/operation
	} {
		_, err := parsePlanXML(raw)
		if err == nil {
			t.Fatalf("parsePlanXML(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestPlanXMLNumericStringsAreParsed(t *testing.T) {
	raw := explainXMLFixture()
	raw = strings.Replace(raw, `cost="10.25"`, `cost="7.5"`, 1)
	raw = strings.Replace(raw, `rows="3"`, `rows="12"`, 1)
	root, err := parsePlanXML(raw)
	if err != nil {
		t.Fatal(err)
	}
	if root.Cost != 7.5 || root.Rows != 12 {
		t.Fatalf("numeric strings not parsed: cost=%v rows=%v", root.Cost, root.Rows)
	}
}

func TestPlanXMLFlattenOrder(t *testing.T) {
	raw := explainXMLFixture()
	root, err := parsePlanXML(raw)
	if err != nil {
		t.Fatal(err)
	}
	flat := planFlatten(root)
	if len(flat) != 3 {
		t.Fatalf("flatten length = %d, want 3 (root + relation + operation)", len(flat))
	}
	if flat[0].Kind != "UPDATE t SET a=1" || flat[0].Name != "UPDATE t SET a=1" {
		t.Fatalf("flatten[0] wrong: %+v", flat[0])
	}
	if flat[1].Kind != "table" || flat[1].Name != "t" {
		t.Fatalf("flatten[1] wrong: %+v", flat[1])
	}
	if flat[2].Kind != "Update" {
		t.Fatalf("flatten[2] wrong: %+v", flat[2])
	}
}
