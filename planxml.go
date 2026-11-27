package main

// planxml.go — parse SQL Server's SHOWPLAN_XML (the SHOWPLAN_XML ON session
// recipe for SQL Server) into the same dialect-neutral planNode tree the
// graphical plan pane renders.
//
// SQL Server emits a well-formed XML document (a <show_plan> wrapper around
// a <plan> node holding relation and operation children); the renderer walks
// it the same way as JSON, so a SQL Server statement gets a graphical plan
// instead of only a text grid — the same gap PostgreSQL and MySQL close today.
//
// The XML is produced by the server, not by a hand-written fixture: the
// element structure is stable across SQL Server versions (the version
// attribute and doctype vary, but the show_plan/plan/relation/operation
// shapes do not).

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// planXMLRoot is the top-level <show_plan> wrapper of SHOWPLAN_XML. It holds
// the <plan> node and tolerates relation/operation nested directly under
// show_plan as well (a minimal server payload).
type planXMLRoot struct {
	Statements string             `xml:"statements,attr"`
	Plan       planXMLPlan        `xml:"plan"`
	Relation   []xmlRelationNode  `xml:"relation"`
	Operation  []xmlOperationNode `xml:"operation"`
}

// planXMLPlan is one <plan> node: the plan header plus its relation and
// operation children.
type planXMLPlan struct {
	Id            string             `xml:"id,attr"`
	Statements    string             `xml:"statements,attr"`
	Cost          string             `xml:"cost,attr"`
	Rows          string             `xml:"rows,attr"`
	ThisExecution string             `xml:"this_execution,attr"`
	Optimistic    string             `xml:"optimistic,attr"`
	PlanType      string             `xml:"plan_type,attr"`
	Database      string             `xml:"database,attr"`
	Relation      []xmlRelationNode  `xml:"relation"`
	Operation     []xmlOperationNode `xml:"operation"`
}

// xmlRelationNode is a <relation> element: the object a plan touches.
type xmlRelationNode struct {
	ObjectSchema string `xml:"object_schema,attr"`
	ObjectId     string `xml:"object_id,attr"`
	Name         string `xml:"name,attr"`
	Aliases      string `xml:"aliases,attr"`
	Database     string `xml:"database,attr"`
	Tags         string `xml:"tags,attr"`
	Lateral      string `xml:"lateral,attr"`
	First        string `xml:"first,attr"`
	Selected     string `xml:"selected,attr"`
	Reference    string `xml:"reference,attr"`
	Select       string `xml:"select,attr"`
	Other        string `xml:"other,attr"`
	Part         string `xml:"part,attr"`
}

// xmlOperationNode is an <operation> element: a planner operator.
type xmlOperationNode struct {
	OperatorType    string          `xml:"operator_type,attr"`
	OperationName   string          `xml:"operation_name,attr"`
	Len             string          `xml:"len,attr"`
	SortInformation string          `xml:"sort_information,attr"`
	DefaultSortDir  string          `xml:"default_sort_direction,attr"`
	DirectSortDir   string          `xml:"direct_sort_direction,attr"`
	Config          []xmlConfigNode `xml:"config"`
}

// xmlConfigNode is an <config> element carrying the operator's estimates.
type xmlConfigNode struct {
	RowsInExecutionPlan string `xml:"rows_in_execution_plan,attr"`
	Options             string `xml:"option,attr"`
	DataGuard           string `xml:"data_guard,attr"`
}

// parsePlanXML parses a SHOWPLAN_XML payload into a planNode tree. The caller
// owns the returned tree; this is a pure conversion, matching the JSON path.
func parsePlanXML(raw string) (*planNode, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("parsePlanXML: empty input")
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	dec.Strict = false
	var root planXMLRoot
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("parsePlanXML: invalid XML plan: %v", err)
	}
	// The plan node can be nested under <show_plan><plan> or direct under
	// <show_plan>; collect whichever exists.
	children, err := planXMLNodes(root)
	if err != nil {
		return nil, err
	}
	if len(children.Relation) == 0 && len(children.Operation) == 0 {
		return nil, fmt.Errorf("parsePlanXML: SHOWPLAN_XML has no plan node")
	}
	plan := planXMLPlan{
		Id:            children.Id,
		Statements:    children.Statements,
		Cost:          children.Cost,
		Rows:          children.Rows,
		ThisExecution: children.ThisExecution,
		Optimistic:    children.Optimistic,
		PlanType:      children.PlanType,
		Database:      children.Database,
		Relation:      children.Relation,
		Operation:     children.Operation,
	}
	// The statement text often rides on the plan element itself; some server
	// payloads put it on the show_plan wrapper — prefer the plan one, fall
	// back to the wrapper when the plan element has none.
	if strings.TrimSpace(plan.Statements) == "" {
		plan.Statements = root.Statements
	}
	node := planNode{
		Kind:     planXMLFirstNonEmpty(plan.Statements, "plan"),
		Name:     planXMLDisplayName(plan),
		Rows:     planXMLInt(plan.Rows),
		Cost:     planXMLFloat(plan.Cost),
		Detail:   planXMLRootDetail(plan),
		Children: planXMLChildren(plan),
	}
	return &node, nil
}

// planXMLNodes returns the plan node found in the XML root: the <plan>
// element when present, else its direct relation/operation children when the
// root carries them directly (a minimal payload).
func planXMLNodes(root planXMLRoot) (planXMLPlan, error) {
	if len(root.Relation) > 0 || len(root.Operation) > 0 {
		return planXMLPlan{
			Relation:  root.Relation,
			Operation: root.Operation,
		}, nil
	}
	plan := root.Plan
	if plan.Id == "" && plan.Statements == "" && plan.Cost == "" &&
		plan.Rows == "" && plan.PlanType == "" && plan.Database == "" {
		return planXMLPlan{}, fmt.Errorf("parsePlanXML: SHOWPLAN_XML has no <plan> node")
	}
	return plan, nil
}

// planXMLChildren walks the plan node's relation and operation children.
func planXMLChildren(root planXMLPlan) []planNode {
	var out []planNode
	for _, rel := range root.Relation {
		out = append(out, planXMLRelationNode(rel))
	}
	for _, op := range root.Operation {
		out = append(out, planXMLOperationNode(op))
	}
	return out
}

// planXMLRelationNode turns a <relation> into a plan node: the object the
// plan touches.
func planXMLRelationNode(n xmlRelationNode) planNode {
	name := n.Name
	if name == "" {
		name = n.ObjectId
	}
	if name == "" {
		if n.ObjectSchema != "" {
			name = n.ObjectSchema + "." + n.ObjectId
		}
	}
	if name == "" {
		name = "relation"
	}
	kind := "relation"
	if n.Lateral == "true" {
		kind = "lateral join"
	} else {
		kind = "table"
	}
	return planNode{
		Kind:   kind,
		Name:   name,
		Detail: planXMLRelationDetail(n),
	}
}

// planXMLOperationNode turns an <operation> into a plan node: the planner
// operator.
func planXMLOperationNode(n xmlOperationNode) planNode {
	opName := n.OperationName
	if opName == "" {
		opName = n.OperatorType
	}
	if opName == "" {
		opName = "operation"
	}
	return planNode{
		Kind:     n.OperatorType,
		Name:     opName,
		Detail:   planXMLOperationDetail(n),
		Children: nil,
	}
}

// planXMLRootDetail renders the plan header's own facts (statement, database).
func planXMLRootDetail(root planXMLPlan) string {
	parts := []string{}
	if strings.TrimSpace(root.Statements) != "" {
		parts = append(parts, "statement="+root.Statements)
	}
	if strings.TrimSpace(root.Database) != "" {
		parts = append(parts, "db="+root.Database)
	}
	return strings.Join(parts, ", ")
}

// planXMLRelationDetail renders the relation's identity facts.
func planXMLRelationDetail(n xmlRelationNode) string {
	parts := []string{}
	if n.ObjectSchema != "" && n.Name != "" {
		parts = append(parts, "schema="+n.ObjectSchema+"."+n.Name)
	} else if n.Name != "" {
		parts = append(parts, "name="+n.Name)
	}
	if n.ObjectId != "" {
		parts = append(parts, "id="+n.ObjectId)
	}
	if n.Aliases != "" {
		parts = append(parts, "aliases="+n.Aliases)
	}
	if n.Database != "" {
		parts = append(parts, "db="+n.Database)
	}
	parts = append(parts, relationTagText(n))
	return strings.Join(parts, ", ")
}

// relationTagText renders the relation's role tags as readable facts. SQL
// Server carries them either as the whole <tags> attribute (a string of
// first=.../selected=... pairs) or as separate attribute pairs; render the
// tags attribute verbatim when present so the server's own text survives.
func relationTagText(n xmlRelationNode) string {
	if strings.TrimSpace(n.Tags) != "" {
		return "tags=" + n.Tags
	}
	return ""
}

// planXMLOperationDetail renders the operation's facts: operator name, lengths
// and sort info. Config-child estimates are shown on the operation.
func planXMLOperationDetail(n xmlOperationNode) string {
	parts := []string{}
	opText := n.OperationName
	if opText == "" {
		opText = n.OperatorType
	}
	if opText != "" {
		parts = append(parts, "op="+opText)
	}
	if n.Len != "" {
		parts = append(parts, fmt.Sprintf("len=%s", n.Len))
	}
	if n.DefaultSortDir != "" || n.DirectSortDir != "" || n.SortInformation != "" {
		sortParts := []string{}
		if n.DefaultSortDir != "" {
			sortParts = append(sortParts, n.DefaultSortDir)
		}
		if n.DirectSortDir != "" {
			sortParts = append(sortParts, n.DirectSortDir)
		}
		if n.SortInformation != "" {
			sortParts = append(sortParts, n.SortInformation)
		}
		parts = append(parts, "sort="+strings.Join(sortParts, " "))
	}
	if len(n.Config) > 0 {
		for _, cfg := range n.Config {
			parts = append(parts, configText(cfg))
		}
	}
	return strings.Join(parts, "; ")
}

// configText renders an <config> element's relevant attributes (the
// operator's per-execution estimates when present).
func configText(c xmlConfigNode) string {
	parts := []string{}
	if c.RowsInExecutionPlan != "" {
		parts = append(parts, "estimated_rows="+c.RowsInExecutionPlan)
	}
	if c.Options != "" {
		parts = append(parts, "options="+c.Options)
	}
	if c.DataGuard != "" {
		parts = append(parts, "data_guard="+c.DataGuard)
	}
	return strings.Join(parts, ", ")
}

// planXMLFirstNonEmpty returns the first non-empty attribute, or a fallback.
func planXMLFirstNonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

// planXMLDisplayName builds a readable name for the plan node: the statement
// text from the header when present, else the plan id/type.
func planXMLDisplayName(root planXMLPlan) string {
	if strings.TrimSpace(root.Statements) != "" {
		return root.Statements
	}
	if strings.TrimSpace(root.Id) != "" {
		return "plan " + root.Id
	}
	if strings.TrimSpace(root.PlanType) != "" {
		return root.PlanType
	}
	return "plan"
}

// planXMLInt parses a server-sent integer attribute (may be a numeric string).
func planXMLInt(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	var n int64
	if _, err := fmt.Sscan(s, &n); err == nil {
		return n
	}
	return 0
}

// planXMLFloat parses a server-sent decimal attribute.
func planXMLFloat(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	var f float64
	if _, err := fmt.Sscan(s, &f); err == nil {
		return f
	}
	return 0
}
