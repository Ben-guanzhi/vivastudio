package main

// plan.go — normalize MySQL 8 and PostgreSQL EXPLAIN JSON into one tree that
// the UI can render with Viva's tree/table widgets. Dialect quirks stop at
// parseExplainJSON; everything downstream sees only *planNode.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// planNode is the dialect-neutral plan node.
//   - Kind: short operator name ("Seq Scan", "Nested Loop", "eq_ref", ...)
//   - Name: the object the operator works on (relation, table, alias, ...)
//   - Detail: human-readable facts worth showing inline
//   - Rows/Cost: planner estimates, 0 when absent or unparsable
type planNode struct {
	Name     string
	Detail   string
	Rows     int64
	Cost     float64
	Children []planNode
	Kind     string
}

const explainShapeHint = "expected PostgreSQL {\"Plan\": {...}} or MySQL 8 {\"query_block\": {...}}"

// parseExplainJSON detects the EXPLAIN dialect from the JSON shape and returns
// a normalized tree. Both dialects may appear directly at the root or as the
// first element of an array. An unrecognized shape is an error with a hint.
func parseExplainJSON(raw string) (*planNode, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("parseExplainJSON: empty input; %s", explainShapeHint)
	}
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, fmt.Errorf("parseExplainJSON: invalid JSON: %v; %s", err, explainShapeHint)
	}
	obj := explainFirstMap(decoded)
	if obj == nil {
		return nil, fmt.Errorf("parseExplainJSON: expected a JSON object (or an array of objects), got %T; %s", decoded, explainShapeHint)
	}
	if pg := explainFirstMap(obj["Plan"]); pg != nil {
		node := explainPGNode(pg)
		return &node, nil
	}
	if qb := explainFirstMap(obj["query_block"]); qb != nil {
		// query_block is a container rather than an operator, so it becomes a
		// small synthetic root holding the table nodes in their original order.
		node := planNode{Kind: "query_block", Name: "query_block"}
		if ci := explainMap(qb["cost_info"]); ci != nil {
			node.Cost = explainFloat(ci["query_cost"])
		}
		node.Children = explainMySQLNodes(qb)
		return &node, nil
	}
	return nil, fmt.Errorf("parseExplainJSON: unrecognized EXPLAIN shape (top-level keys %v); %s", explainKeys(obj), explainShapeHint)
}

// explainFirstMap accepts an object, or the first object in an array.
func explainFirstMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	if items, ok := v.([]any); ok {
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				return m
			}
		}
	}
	return nil
}

func explainMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func explainKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// explainString stringifies the scalar shapes EXPLAIN actually emits. Arrays
// (MySQL's Extra can be one) are joined so no detail is silently dropped.
func explainString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			if s := explainString(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

// explainInt / explainFloat use fmt.Sscan so string-encoded numbers ("123",
// "4.56") work as well as JSON numbers. Anything unparsable becomes 0 instead
// of failing the whole parse.
func explainInt(v any) int64 {
	s := strings.TrimSpace(explainString(v))
	if s == "" {
		return 0
	}
	var n int64
	if _, err := fmt.Sscan(s, &n); err == nil {
		return n
	}
	var f float64
	if _, err := fmt.Sscan(s, &f); err == nil {
		return int64(f)
	}
	return 0
}

func explainFloat(v any) float64 {
	s := strings.TrimSpace(explainString(v))
	if s == "" {
		return 0
	}
	var f float64
	if _, err := fmt.Sscan(s, &f); err == nil {
		return f
	}
	return 0
}

// explainPGNode converts one PostgreSQL "Plan" object, including its children.
func explainPGNode(m map[string]any) planNode {
	n := planNode{
		Kind: explainString(m["Node Type"]),
		Rows: explainInt(m["Plan Rows"]),
		Cost: explainFloat(m["Total Cost"]),
	}
	rel := explainString(m["Relation Name"])
	schema := explainString(m["Schema"])
	alias := explainString(m["Alias"])
	idx := explainString(m["Index Name"])
	cte := explainString(m["CTE Name"])
	subplan := explainString(m["Subplan Name"])

	switch {
	case rel != "":
		n.Name = rel
	case alias != "":
		n.Name = alias
	case idx != "":
		n.Name = idx
	case cte != "":
		n.Name = cte
	case subplan != "":
		n.Name = subplan
	case n.Kind != "":
		n.Name = n.Kind
	default:
		n.Name = "Plan"
	}

	var parts []string
	if rel != "" {
		target := rel
		if schema != "" {
			target = schema + "." + rel
		}
		if alias != "" && alias != rel {
			target += " " + alias
		}
		parts = append(parts, "on "+target)
	}
	if idx != "" {
		parts = append(parts, "index: "+idx)
	}
	for _, fact := range []struct{ key, label string }{
		{"Filter", "filter"},
		{"Index Cond", "index cond"},
		{"Hash Cond", "hash cond"},
		{"Merge Cond", "merge cond"},
		{"Join Type", "join"},
		{"Strategy", "strategy"},
		{"Sort Key", "sort key"},
		{"Group Key", "group key"},
	} {
		if s := explainString(m[fact.key]); s != "" {
			parts = append(parts, fact.label+": "+s)
		}
	}
	n.Detail = strings.Join(parts, "; ")

	n.Children = explainPGChildren(m["Plans"])
	// EXPLAIN (ANALYZE, VERBOSE) may attach initplans/subplans alongside Plans.
	for _, key := range []string{"InitPlan", "SubPlans"} {
		n.Children = append(n.Children, explainPGChildren(m[key])...)
	}
	return n
}

func explainPGChildren(v any) []planNode {
	switch x := v.(type) {
	case map[string]any:
		return []planNode{explainPGNode(x)}
	case []any:
		out := make([]planNode, 0, len(x))
		for _, item := range x {
			if m := explainMap(item); m != nil {
				out = append(out, explainPGNode(m))
			}
		}
		return out
	}
	return nil
}

// explainMySQLNodes walks a MySQL query_block and returns plan nodes in
// document order. Wrapper objects (nested_loop elements, materialized
// subqueries, ordering_operation, ...) are traversed, not emitted as nodes.
func explainMySQLNodes(v any) []planNode {
	switch x := v.(type) {
	case []any:
		var out []planNode
		for _, item := range x {
			out = append(out, explainMySQLNodes(item)...)
		}
		return out
	case map[string]any:
		if _, isTable := x["table_name"]; isTable {
			n := explainMySQLTable(x)
			// A materialized subquery can hang off a table node.
			for _, key := range explainKeys(x) {
				n.Children = append(n.Children, explainMySQLNodes(x[key])...)
			}
			return []planNode{n}
		}
		var out []planNode
		for _, key := range explainKeys(x) {
			out = append(out, explainMySQLNodes(x[key])...)
		}
		return out
	}
	return nil
}

func explainMySQLTable(m map[string]any) planNode {
	name := explainString(m["table_name"])
	if name == "" {
		name = explainString(m["alias"])
	}
	if name == "" {
		name = "table"
	}
	kind := explainString(m["access_type"])
	if kind == "" {
		kind = "table"
	}
	n := planNode{
		Name: name,
		Kind: kind,
		Rows: explainInt(m["rows"]),
	}
	if ci := explainMap(m["cost_info"]); ci != nil {
		n.Cost = explainFloat(ci["prefix_cost"])
		if n.Cost == 0 {
			n.Cost = explainFloat(ci["query_cost"])
		}
	}

	var parts []string
	if t := explainString(m["access_type"]); t != "" {
		parts = append(parts, "type="+t)
	}
	if k := explainString(m["key"]); k != "" {
		parts = append(parts, "key="+k)
	}
	if pk := explainString(m["possible_keys"]); pk != "" {
		parts = append(parts, "possible_keys="+pk)
	}
	if filtered := strings.TrimSpace(explainString(m["filtered"])); filtered != "" {
		var probe float64
		if _, err := fmt.Sscan(filtered, &probe); err == nil && !strings.HasSuffix(filtered, "%") {
			filtered += "%"
		}
		parts = append(parts, "filtered="+filtered)
	}
	if alias := explainString(m["alias"]); alias != "" && alias != name {
		parts = append(parts, "alias="+alias)
	}
	if extra := explainString(m["Extra"]); extra != "" {
		parts = append(parts, "extra="+extra)
	}
	if part := explainString(m["partition"]); part != "" {
		parts = append(parts, "partition="+part)
	}
	n.Detail = strings.Join(parts, ", ")
	return n
}

// planRows counts this node and every descendant.
func planRows(n *planNode) int {
	if n == nil {
		return 0
	}
	count := 1
	for i := range n.Children {
		count += planRows(&n.Children[i])
	}
	return count
}

// planFlatten returns a breadth-first copy of the tree for table rendering.
func planFlatten(n *planNode) []planNode {
	if n == nil {
		return nil
	}
	out := []planNode{*n}
	queue := []*planNode{n}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for i := range cur.Children {
			out = append(out, cur.Children[i])
			queue = append(queue, &cur.Children[i])
		}
	}
	return out
}
