package main

// plan_test.go — EXPLAIN JSON normalization: PG's nested "Plan"/"Plans" and
// MySQL 8's query_block/nested_loop both become the same planNode tree, with
// stable BFS order for the UI table. Inputs are built with encoding/json so
// the fixtures stay valid JSON even when a field is deliberately a numeric
// string (the driver sends those in the wild).

import (
	"encoding/json"
	"strings"
	"testing"
)

func explainJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshalling fixture: %v", err)
	}
	return string(b)
}

// TestParseExplainJSONPostgresNestedLoop is a typical PG tree: a Nested Loop
// with a Seq Scan child and an Index Scan child (the latter with a filter).
func TestParseExplainJSONPostgresNestedLoop(t *testing.T) {
	raw := explainJSON(t, map[string]any{
		"Plan": map[string]any{
			"Node Type": "Nested Loop", "Join Type": "Inner",
			"Plan Rows": 120, "Total Cost": 256.75,
			"Hash Cond": "(o.customer_id = c.id)",
			"Plans": []any{
				map[string]any{
					"Node Type": "Seq Scan", "Relation Name": "orders",
					"Schema": "public", "Alias": "o",
					"Plan Rows": 500, "Total Cost": 15.0,
					"Filter": "(status = 'paid'::text)",
				},
				map[string]any{
					"Node Type": "Index Scan", "Relation Name": "customers",
					"Schema": "public", "Alias": "c",
					"Index Name": "customers_pkey",
					"Plan Rows":  1, "Total Cost": 3.5,
					"Index Cond": "(c.id = o.customer_id)",
				},
			},
		},
	})
	root, err := parseExplainJSON(raw)
	if err != nil {
		t.Fatalf("PG parse: %v", err)
	}
	if root.Kind != "Nested Loop" || root.Rows != 120 || root.Cost != 256.75 {
		t.Fatalf("PG root wrong: %+v", root)
	}
	if !strings.Contains(root.Detail, "hash cond") {
		t.Fatalf("PG root detail missing join fact: %q", root.Detail)
	}
	if planRows(root) != 3 {
		t.Fatalf("PG planRows = %d, want 3", planRows(root))
	}
	flat := planFlatten(root)
	if len(flat) != 3 || flat[0].Kind != "Nested Loop" || flat[1].Kind != "Seq Scan" || flat[2].Kind != "Index Scan" {
		t.Fatalf("PG BFS order wrong: %+v", flat)
	}
	if flat[1].Name != "orders" || !strings.Contains(flat[1].Detail, "on public.orders o") || !strings.Contains(flat[1].Detail, "filter:") {
		t.Fatalf("PG Seq Scan detail wrong: %+v", flat[1])
	}
	if flat[2].Name != "customers" || !strings.Contains(flat[2].Detail, "index: customers_pkey") || flat[2].Rows != 1 {
		t.Fatalf("PG Index Scan detail wrong: %+v", flat[2])
	}
}

// TestParseExplainJSONPostgresArrayRoot also covers the "[{Plan:...}]" shape.
func TestParseExplainJSONPostgresArrayRoot(t *testing.T) {
	raw := explainJSON(t, []any{map[string]any{
		"Plan": map[string]any{
			"Node Type": "Result", "Plan Rows": "1", "Total Cost": "0.01",
		},
	}})
	root, err := parseExplainJSON(raw)
	if err != nil {
		t.Fatalf("PG array-root parse: %v", err)
	}
	if root.Kind != "Result" || root.Rows != 1 || root.Cost != 0.01 {
		t.Fatalf("string-encoded PG numbers not parsed: %+v", root)
	}
}

// TestParseExplainJSONMySQLNestedLoop is a typical MySQL 8 query_block with
// two joined tables in a nested_loop, plus a covering index.
func TestParseExplainJSONMySQLNestedLoop(t *testing.T) {
	raw := explainJSON(t, map[string]any{
		"query_block": map[string]any{
			"select_id": 1,
			"cost_info": map[string]any{"query_cost": "42.60"},
			"nested_loop": []any{
				map[string]any{
					"table": map[string]any{
						"table_name": "users", "access_type": "ref",
						"possible_keys": "PRIMARY", "key": "PRIMARY",
						"rows": "10", "filtered": "100.00",
						"cost_info": map[string]any{"prefix_cost": "12.50"},
					},
				},
				map[string]any{
					"table": map[string]any{
						"table_name": "orders", "alias": "o",
						"access_type": "eq_ref", "key": "idx_user",
						"rows": "2", "filtered": "50.00",
						"Extra": "Using index",
					},
				},
			},
		},
	})
	root, err := parseExplainJSON(raw)
	if err != nil {
		t.Fatalf("MySQL parse: %v", err)
	}
	if root.Kind != "query_block" || root.Cost != 42.6 {
		t.Fatalf("MySQL root wrong: %+v", root)
	}
	if planRows(root) != 3 {
		t.Fatalf("MySQL planRows = %d, want 3", planRows(root))
	}
	flat := planFlatten(root)
	if len(flat) != 3 {
		t.Fatalf("MySQL flatten length = %d, want 3", len(flat))
	}
	if flat[1].Name != "users" || flat[1].Kind != "ref" || flat[1].Rows != 10 || flat[1].Cost != 12.5 {
		t.Fatalf("MySQL first table wrong: %+v", flat[1])
	}
	if !strings.Contains(flat[1].Detail, "type=ref") || !strings.Contains(flat[1].Detail, "key=PRIMARY") || !strings.Contains(flat[1].Detail, "filtered=100.00%") {
		t.Fatalf("MySQL first detail wrong: %q", flat[1].Detail)
	}
	if flat[2].Name != "orders" || flat[2].Kind != "eq_ref" || flat[2].Rows != 2 {
		t.Fatalf("MySQL second table wrong: %+v", flat[2])
	}
	if !strings.Contains(flat[2].Detail, "alias=o") || !strings.Contains(flat[2].Detail, "extra=Using index") {
		t.Fatalf("MySQL second detail wrong: %q", flat[2].Detail)
	}
}

// TestParseExplainJSONMySQLArrayRootAndSingleTable covers the array-root shape
// and a query_block whose table is an object rather than a nested_loop.
func TestParseExplainJSONMySQLArrayRootAndSingleTable(t *testing.T) {
	raw := explainJSON(t, []any{map[string]any{
		"query_block": map[string]any{
			"table": map[string]any{
				"table_name": "t1", "access_type": "ALL", "rows": 7,
			},
		},
	}})
	root, err := parseExplainJSON(raw)
	if err != nil {
		t.Fatalf("MySQL single-table parse: %v", err)
	}
	if planRows(root) != 2 {
		t.Fatalf("planRows = %d, want 2", planRows(root))
	}
	child := planFlatten(root)[1]
	if child.Kind != "ALL" || child.Name != "t1" || child.Rows != 7 {
		t.Fatalf("single table wrong: %+v", child)
	}
}

func TestParseExplainJSONErrors(t *testing.T) {
	bad := []string{
		``,
		`not json at all`,
		`[1, 2, 3]`,
		explainJSON(t, map[string]any{"hello": "world"}),
	}
	for _, raw := range bad {
		node, err := parseExplainJSON(raw)
		if err == nil {
			t.Fatalf("parseExplainJSON(%q) unexpectedly succeeded: %+v", raw, node)
		}
		if node != nil {
			t.Fatalf("failed parse returned a non-nil node: %+v", node)
		}
		if !strings.Contains(err.Error(), "PostgreSQL") || !strings.Contains(err.Error(), "MySQL") {
			t.Fatalf("error lacks a useful hint: %v", err)
		}
	}
}

func TestParseExplainJSONNumericStringTolerance(t *testing.T) {
	raw := explainJSON(t, map[string]any{
		"Plan": map[string]any{
			"Node Type": "Seq Scan", "Relation Name": "odd",
			"Plan Rows": "not-a-number", "Total Cost": map[string]any{"oops": 1},
		},
	})
	root, err := parseExplainJSON(raw)
	if err != nil {
		t.Fatalf("tolerant parse should not fail: %v", err)
	}
	if root.Rows != 0 || root.Cost != 0 {
		t.Fatalf("bad numeric fields should become 0: %+v", root)
	}
}

func TestPlanRowsAndFlattenNil(t *testing.T) {
	if got := planRows(nil); got != 0 {
		t.Fatalf("planRows(nil) = %d, want 0", got)
	}
	if got := planFlatten(nil); got != nil {
		t.Fatalf("planFlatten(nil) = %v, want nil", got)
	}
	// A three-level tree proves BFS, not DFS: siblings precede grandchildren.
	root := &planNode{Kind: "r", Children: []planNode{
		{Kind: "a", Children: []planNode{{Kind: "a1"}}},
		{Kind: "b", Children: []planNode{{Kind: "b1"}}},
	}}
	flat := planFlatten(root)
	want := []string{"r", "a", "b", "a1", "b1"}
	if len(flat) != len(want) {
		t.Fatalf("flat length = %d, want %d", len(flat), len(want))
	}
	for i, kind := range want {
		if flat[i].Kind != kind {
			t.Fatalf("flat[%d] = %q, want %q", i, flat[i].Kind, kind)
		}
	}
}
