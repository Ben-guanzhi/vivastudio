package main

// planoracle.go — parse Oracle's DBMS_XPLAN.DISPLAY text plan (verified on a
// real Oracle 23ai/26ai instance, 2026-11) into the same planNode tree the
// graphical pane renders.
//
// The real output has a fixed table:
//
//	| Id  | Operation                   | Name        | Rows  | Bytes | Cost (%CPU)| Time     |
//	|   0 | SELECT STATEMENT            |             |     1 |    56 |     1   (0)| 00:00:01 |
//	|   1 |  TABLE ACCESS BY INDEX ROWID| VIVA_PROBE  |     1 |    56 |     1   (0)| 00:00:01 |
//	|*  2 |   INDEX UNIQUE SCAN         | SYS_C008727 |     1 |       |     1   (0)| 00:00:01 |
//
// The Id column is the node identity; the leading spaces before Operation
// encode the tree depth (one space per level, child indented under parent).
// A leading '*' in Id marks a predicate-bearing step; the "Predicate
// Information" section below names it. We keep the table as the tree and
// attach predicates verbatim, so nothing is invented.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	// Oracle plan row: optional '*' before the id, then the pipe-separated
	// columns. The first column is the operation id, second the operation
	// (with leading spaces for depth), third the object name.
	// Keep leading spaces in the Operation column (group 3): they encode the
	// tree depth. The trailing `\s*` before the pipe is removed from the group
	// by making the separator non-greedy up to the first pipe.
	oraclePlanRowRE = regexp.MustCompile(`^\|\s*(\*?)\s*(\d+)\s*\|([^|]*)\|(.*)$`)
	// Predicate line: "   2 - access(\"ID\"=1)" or "   2 - filter(...)".
	oraclePredicateRE = regexp.MustCompile(`^\s*(\d+)\s*-\s*(access|filter)\((.*)\)\s*$`)
)

// parseOraclePlan parses a DBMS_XPLAN.DISPLAY text table into a planNode tree.
// Anything that is not the plan table (headers, query-block names, predicate
// sections) is ignored; only the "| n | Operation | ..." rows become nodes.
func parseOraclePlan(raw string) (*planNode, error) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var nodes []oracleRow
	predicates := map[int][]string{}
	for _, line := range lines {
		if m := oraclePredicateRE.FindStringSubmatch(line); m != nil {
			id, _ := strconv.Atoi(m[1])
			predicates[id] = append(predicates[id], m[2]+"("+m[3]+")")
			continue
		}
		if m := oraclePlanRowRE.FindStringSubmatch(line); m != nil {
			id, _ := strconv.Atoi(m[2])
			operation := m[3] // keep leading spaces: they encode tree depth
			rest := strings.Split(m[4], "|")
			name := ""
			if len(rest) > 0 {
				name = strings.TrimSpace(rest[0])
			}
			rows, bytes, cost := int64(0), int64(0), float64(0)
			var cpu string
			if len(rest) > 3 {
				rows, _ = strconv.ParseInt(strings.TrimSpace(rest[1]), 10, 64)
				bytes, _ = strconv.ParseInt(strings.TrimSpace(rest[2]), 10, 64)
				cost, cpu = oracleCost(rest[3])
			}
			nodes = append(nodes, oracleRow{
				ID: id, Star: m[1] == "*", Operation: operation, Name: name,
				Rows: rows, Bytes: bytes, Cost: cost, CPU: cpu,
			})
		}
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("parseOraclePlan: no plan table rows found")
	}
	// Build a tree from indentation. In DBMS_XPLAN each child is indented one
	// extra space in the Operation column relative to its parent. Normalize
	// the smallest indent seen to zero, and treat one extra space as one level.
	var root *planNode
	type frame struct {
		depth int
		node  *planNode
	}
	stack := []frame{}
	minIndent := -1
	for _, row := range nodes {
		spaces := len(row.Operation) - len(strings.TrimLeft(row.Operation, " "))
		if minIndent < 0 || spaces < minIndent {
			minIndent = spaces
		}
	}
	for _, row := range nodes {
		spaces := len(row.Operation) - len(strings.TrimLeft(row.Operation, " "))
		depth := spaces - minIndent
		node := planNode{
			Kind: strings.TrimSpace(row.Operation),
			Name: row.Name,
			Rows: row.Rows,
			Cost: row.Cost,
		}
		var parts []string
		if row.Bytes > 0 {
			parts = append(parts, fmt.Sprintf("bytes=%d", row.Bytes))
		}
		if row.CPU != "" {
			parts = append(parts, "cpu="+row.CPU)
		}
		if ps := predicates[row.ID]; len(ps) > 0 {
			parts = append(parts, strings.Join(ps, ", "))
		}
		node.Detail = strings.Join(parts, ", ")

		for len(stack) > 0 && stack[len(stack)-1].depth >= depth {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			root = &node
			stack = []frame{{depth, root}}
		} else {
			parent := stack[len(stack)-1].node
			parent.Children = append(parent.Children, node)
			stack = append(stack, frame{depth, &parent.Children[len(parent.Children)-1]})
		}
	}
	if root == nil || root.Kind == "" {
		return nil, fmt.Errorf("parseOraclePlan: empty root")
	}
	return root, nil
}

// oracleCost parses "1   (0)" into cost=1 and cpu="0".
func oracleCost(s string) (float64, string) {
	s = strings.TrimSpace(s)
	var cost float64
	var cpu string
	if i := strings.Index(s, "("); i >= 0 {
		_, _ = fmt.Sscan(strings.TrimSpace(s[:i]), &cost)
		j := strings.Index(s[i:], ")")
		if j > 0 {
			cpu = strings.TrimSpace(s[i+1 : i+j])
		}
	} else {
		_, _ = fmt.Sscan(s, &cost)
	}
	return cost, cpu
}

// maybeOraclePlan parses the Oracle text plan only for the Oracle family; the
// engine check lives in this dialect-owner file so the common plan effect
// stays engine-blind (docs/design-drafts.md C).
func maybeOraclePlan(kind, raw string) (*planNode, error) {
	if kernelKind(kind) != "oracle" {
		return nil, nil
	}
	return parseOraclePlan(raw)
}

// oracleRow is one parsed "| n | Operation | ..." plan row.
type oracleRow struct {
	ID          int
	Star        bool
	Operation   string
	Name        string
	Rows, Bytes int64
	Cost        float64
	CPU         string
}
