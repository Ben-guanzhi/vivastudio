package main

// tree.go — the object tree: connections, schemas, tables, columns.
//
// The shape is DBeaver's database navigator: a connection is a root, its
// schemas hang under it, tables under a schema, and a table's columns under
// the table — each level loading lazily, on the first expansion. A MySQL
// database with 200 tables is unusable as a flat list, so the tree earns its
// keep by grouping and by collapsing.
//
// Two rules carry over from dbstudio's tree:
//
//   - An object's name is shown in the context of its parent. A table is
//     "sys_dict_data" under "campus_imaotai", never "campus_imaotai.sys_dict_data"
//     repeated on every row: the schema is the row above it.
//   - The tree is the application's structure. Viva's Tree reports a branch
//     toggled and a row chosen; the model owns what is open.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/ui"
)

// treeRowKind says what a visible row is.
type treeRowKind int

const (
	treeSchema treeRowKind = iota
	treeTable
	treeView
	treeColumn
	// The extra-metadata rows (DBeaver's navigator groups): a table branch
	// carries its indexes, foreign keys and triggers; a schema branch its
	// sequences and routines. Each group is itself a branch, loaded lazily
	// with its parent's expansion.
	treeIndexGroup
	treeIndex
	treeFKGroup
	treeFK
	treeTriggerGroup
	treeTrigger
	treeSeqGroup
	treeSeq
	treeRoutineGroup
	treeRoutine
	// The object kinds the navigator grew afterwards: user-defined enum types
	// (a schema's own objects, like sequences) and the table's CHECK
	// constraints and partitions (a table's own objects, like triggers).
	treeEnumGroup
	treeEnumType
	treeCheckGroup
	treeCheck
	treePartitionGroup
	treePartition
	// The Oracle-family object kinds: PL/SQL packages, scheduled jobs and
	// synonyms. A schema's own objects, like sequences.
	treePackageGroup
	treePackage
	treeJobGroup
	treeJob
	treeSynonymGroup
	treeSynonym
)

// treeRow is one visible row of the object tree.
type treeRow struct {
	Kind     treeRowKind
	Schema   string
	Table    string
	Column   dbcore.ColumnInfo
	Index    dbcore.IndexInfo
	Foreign  dbcore.ForeignKeyInfo
	Trigger  dbcore.TriggerInfo
	Sequence dbcore.SequenceInfo
	Routine  dbcore.RoutineInfo
	Enum     dbcore.EnumTypeInfo
	Check    dbcore.CheckConstraintInfo
	Part     dbcore.PartitionInfo
	Package  dbcore.PackageInfo
	Job      dbcore.JobInfo
	Synonym  dbcore.SynonymInfo
	Label    string
	Comment  string // the engine's object comment, when it reported one
	Rows     string // the row-count text, tables only
	Depth    int
	Branch   bool // has children (a schema or a table with columns)
	Open     bool // children shown
	ConnName string
}

// treeState is the model's tree: the visible rows, what is open, and the
// filter. Rows are re-derived when the catalog or the filter changes, not per
// frame — a tree of 200 rows rebuilt every paint is the frame cost dbstudio's
// navigator avoids by keeping the structure in the model.
type treeState struct {
	rows    []treeRow
	version uint64 // the catalog version the rows were derived from
	filter  string
	open    map[string]bool // schema names that are open
	// tablesOpen names "schema\x00table" keys whose columns are showing.
	// Columns load lazily on the first expansion (DBeaver's signature
	// interaction: the tree asks the server for the columns the first time
	// a table is opened, not when the catalog loads).
	tablesOpen map[string]bool
	// groupsOpen names "schema\x00table\x00group" (and "schema\x00group")
	// keys whose extra-metadata group is showing. The group's data rides
	// the parent's lazy fetch, so opening a group never hits the server.
	groupsOpen map[string]bool
	// allOpen is the "expand all" state for schemas: with it set, a schema
	// that was not explicitly closed is open.
	allOpen bool
}

// rebuild derives the visible rows from the catalog and the filter.
//
// A filter matches a table by name (substring, case-insensitive); the schemas
// that hold no match are left out entirely, so the tree shows only what the
// user asked for. Without a filter the schemas keep their catalog order, and
// their tables are sorted by name — the catalog order is engine-defined and
// often useless (MySQL returns information_schema first).
func (t *treeState) rebuild(schemas []schemaNode, version uint64) {
	t.version = version
	q := strings.ToLower(strings.TrimSpace(t.filter))
	var out []treeRow
	for _, s := range schemas {
		tables := make([]tableNode, len(s.Tables))
		copy(tables, s.Tables)
		sort.SliceStable(tables, func(i, j int) bool { return tables[i].Name < tables[j].Name })
		matched := make([]tableNode, 0, len(tables))
		for _, tb := range tables {
			if q == "" || strings.Contains(strings.ToLower(tb.Name), q) {
				matched = append(matched, tb)
			}
		}
		if q != "" && len(matched) == 0 {
			continue // a schema with no match is not worth a row
		}
		open := t.allOpen || t.open[s.Name]
		// A filter opens the branches that hold matches: the user asked for
		// objects, and a match hidden behind a closed schema looks like no
		// match at all.
		if q != "" {
			open = true
		}
		out = append(out, treeRow{
			Kind: treeSchema, Schema: s.Name, Label: s.Name,
			Branch: true, Open: open, Depth: 0,
		})
		if !open {
			continue
		}
		for _, tb := range matched {
			kind := treeTable
			if tb.Type != "table" {
				kind = treeView
			}
			key := s.Name + "\x00" + tb.Name
			openTable := t.tablesOpen[key]
			out = append(out, treeRow{
				Kind: kind, Schema: s.Name, Table: tb.Name, Label: tb.Name,
				Rows: tb.RowsText, Comment: tb.Comment, Depth: 1, Branch: openTable,
				Open: openTable,
			})
			// The children of an open table: columns (the row's shape), then
			// the extra-metadata groups DBeaver's navigator shows — indexes,
			// foreign keys, triggers. A group with no rows stays hidden
			// (SQLite has no routines; a table without triggers shows none).
			if openTable {
				for _, col := range tb.Columns {
					out = append(out, treeRow{
						Kind: treeColumn, Schema: s.Name, Table: tb.Name,
						Column: col, Label: col.Name + "  " + col.Type,
						Depth: 2,
					})
				}
				out = t.appendTableGroups(out, s.Name, tb)
			}
		}
		// The schema's own extra objects (sequences, routines), loaded with
		// the schema's first expansion and shown as groups like a table's.
		out = t.appendSchemaGroups(out, s)
	}
	t.rows = out
}

// appendTableGroups adds the table's extra-metadata groups (indexes, foreign
// keys, triggers) after its columns. Each group is a collapsible branch; a
// group with nothing inside is not shown at all.
func (t *treeState) appendTableGroups(out []treeRow, schema string, tb tableNode) []treeRow {
	type group struct {
		kind  treeRowKind
		leaf  treeRowKind
		title string
		n     int
	}
	groups := []group{
		{treeIndexGroup, treeIndex, tr("索引"), len(tb.Indexes)},
		{treeFKGroup, treeFK, tr("外键"), len(tb.Foreigns)},
		{treeTriggerGroup, treeTrigger, tr("触发器"), len(tb.Triggers)},
		{treeCheckGroup, treeCheck, tr("检查约束"), len(tb.Checks)},
		{treePartitionGroup, treePartition, tr("分区"), len(tb.Partitions)},
	}
	for _, g := range groups {
		if g.n == 0 {
			continue
		}
		key := schema + "\x00" + tb.Name + "\x00" + g.title
		open := t.groupsOpen[key]
		out = append(out, treeRow{
			Kind: g.kind, Schema: schema, Table: tb.Name, Label: g.title,
			Depth: 2, Branch: true, Open: open,
		})
		if !open {
			continue
		}
		for i := 0; i < g.n; i++ {
			row := treeRow{Kind: g.leaf, Schema: schema, Table: tb.Name, Depth: 3}
			switch g.leaf {
			case treeIndex:
				row.Index = tb.Indexes[i]
				row.Label = treeIndexLabel(tb.Indexes[i])
			case treeFK:
				row.Foreign = tb.Foreigns[i]
				row.Label = treeFKLabel(tb.Foreigns[i])
			case treeTrigger:
				row.Trigger = tb.Triggers[i]
				row.Label = treeTriggerLabel(tb.Triggers[i])
			case treeCheck:
				row.Check = tb.Checks[i]
				row.Label = treeCheckLabel(tb.Checks[i])
			case treePartition:
				row.Part = tb.Partitions[i]
				row.Label = treePartitionLabel(tb.Partitions[i])
			}
			out = append(out, row)
		}
	}
	return out
}

// appendSchemaGroups adds the schema-level extra objects (sequences,
// routines) once their lazy fetch has landed. Engines without the concept
// land with ExtraLoaded and empty lists — nothing shows, nothing re-asks.
func (t *treeState) appendSchemaGroups(out []treeRow, s schemaNode) []treeRow {
	if !s.ExtraLoaded {
		return out
	}
	type group struct {
		kind  treeRowKind
		leaf  treeRowKind
		title string
		n     int
	}
	groups := []group{
		{treeSeqGroup, treeSeq, tr("序列"), len(s.Sequences)},
		{treeRoutineGroup, treeRoutine, tr("过程与函数"), len(s.Routines)},
		{treeEnumGroup, treeEnumType, tr("枚举类型"), len(s.EnumTypes)},
		// The Oracle-family families. Each is empty on an engine that does
		// not have it, so the group simply does not appear there.
		{treePackageGroup, treePackage, tr("包"), len(s.Packages)},
		{treeJobGroup, treeJob, tr("作业"), len(s.Jobs)},
		{treeSynonymGroup, treeSynonym, tr("同义词"), len(s.Synonyms)},
	}
	for _, g := range groups {
		if g.n == 0 {
			continue
		}
		key := s.Name + "\x00" + g.title
		open := t.groupsOpen[key]
		out = append(out, treeRow{
			Kind: g.kind, Schema: s.Name, Label: g.title,
			Depth: 1, Branch: true, Open: open,
		})
		if !open {
			continue
		}
		for i := 0; i < g.n; i++ {
			row := treeRow{Kind: g.leaf, Schema: s.Name, Depth: 2}
			switch g.leaf {
			case treeSeq:
				row.Sequence = s.Sequences[i]
				row.Label = s.Sequences[i].Name
			case treeRoutine:
				row.Routine = s.Routines[i]
				row.Label = treeRoutineLabel(s.Routines[i])
			case treeEnumType:
				row.Enum = s.EnumTypes[i]
				row.Label = treeEnumLabel(s.EnumTypes[i])
			case treePackage:
				row.Package = s.Packages[i]
				row.Label = treePackageLabel(s.Packages[i])
			case treeJob:
				row.Job = s.Jobs[i]
				row.Label = treeJobLabel(s.Jobs[i])
			case treeSynonym:
				row.Synonym = s.Synonyms[i]
				row.Label = treeSynonymLabel(s.Synonyms[i])
			}
			out = append(out, row)
		}
	}
	return out
}

// treeIndexLabel renders one index row: the name, then the columns it spans.
func treeIndexLabel(idx dbcore.IndexInfo) string {
	if len(idx.Columns) == 0 {
		return idx.Name
	}
	return idx.Name + " (" + strings.Join(idx.Columns, ", ") + ")"
}

// treeFKLabel renders one foreign key row: the local columns pointing at the
// referenced table.
func treeFKLabel(fk dbcore.ForeignKeyInfo) string {
	label := fk.Name
	if len(fk.Columns) > 0 {
		label += " (" + strings.Join(fk.Columns, ", ") + ")"
	}
	if fk.RefTable != "" {
		label += " → " + fk.RefTable
	}
	return label
}

// treeTriggerLabel renders one trigger row: the name, then the engine's own
// timing/event vocabulary.
func treeTriggerLabel(tr dbcore.TriggerInfo) string {
	label := tr.Name
	if tr.Timing != "" || tr.Event != "" {
		label += " (" + strings.TrimSpace(tr.Timing+" "+tr.Event) + ")"
	}
	return label
}

// treeRoutineLabel marks a routine's kind: DBeaver's procedure/function
// distinction, which the SQL to run depends on.
func treeRoutineLabel(r dbcore.RoutineInfo) string {
	kind := "PROC"
	if r.Kind == dbcore.RoutineFunction {
		kind = "FUNC"
	}
	return kind + " " + r.Name
}

// treeEnumLabel renders one enum type row: the name, then its labels in
// declaration order — the type's whole definition, in one row.
func treeEnumLabel(e dbcore.EnumTypeInfo) string {
	if len(e.Labels) == 0 {
		return e.Name
	}
	return e.Name + " (" + strings.Join(e.Labels, ", ") + ")"
}

// treePackageLabel renders one package row: the name, then which halves
// exist and the compile status. A body-only package is a real state (a
// specification under revision), so both flags are shown.
func treePackageLabel(p dbcore.PackageInfo) string {
	var parts []string
	if p.HasSpec {
		parts = append(parts, tr("规范"))
	}
	if p.HasBody {
		parts = append(parts, tr("主体"))
	}
	label := p.Name
	if len(parts) > 0 {
		label += " [" + strings.Join(parts, "+") + "]"
	}
	if p.Status != "" && !strings.EqualFold(p.Status, "VALID") {
		label += " " + p.Status
	}
	return label
}

// treeJobLabel renders one job row: the name, then its kind and next run.
func treeJobLabel(j dbcore.JobInfo) string {
	label := j.Name
	if j.Kind != "" {
		label += " · " + j.Kind
	}
	if j.NextRun != "" {
		label += " → " + j.NextRun
	}
	if j.Enabled != "" && !strings.EqualFold(j.Enabled, "ENABLED") &&
		!strings.EqualFold(j.Enabled, "TRUE") {
		label += " (" + j.Enabled + ")"
	}
	return label
}

// treeSynonymLabel renders one synonym row: the name and what it resolves
// to, which is the whole point of a synonym.
func treeSynonymLabel(s dbcore.SynonymInfo) string {
	label := s.Name
	target := s.TargetName
	if s.TargetOwner != "" {
		target = s.TargetOwner + "." + s.TargetName
	}
	if target != "" {
		label += " → " + target
	}
	if s.Owner != "" && strings.EqualFold(s.Owner, "PUBLIC") {
		label += " (PUBLIC)"
	}
	return label
}

// treeCheckLabel renders one CHECK constraint row: the name, then the
// expression the engine stores.
func treeCheckLabel(c dbcore.CheckConstraintInfo) string {
	if c.Expression == "" {
		return c.Name
	}
	return c.Name + " " + c.Expression
}

// treePartitionLabel renders one partition row: the name and the bound the
// engine reports for it.
func treePartitionLabel(p dbcore.PartitionInfo) string {
	label := p.Name
	if p.Bound != "" {
		label += " (" + p.Bound + ")"
	}
	return label
}

// treeIndexIcon marks an index's shape: a key for the primary, a star for a
// unique one, a plain mark otherwise.
func treeIndexIcon(idx dbcore.IndexInfo) string {
	if idx.Primary {
		return "⚿"
	}
	if idx.Unique {
		return "✦"
	}
	return "⋮"
}

// treeGroupSize is the group row's count text: how many objects the group
// holds (read from the catalog node the row came from).
func (m *model) treeGroupSize(schema, table, title string) string {
	if table != "" {
		for _, s := range m.schemas {
			if s.Name != schema {
				continue
			}
			for _, tb := range s.Tables {
				if tb.Name != table {
					continue
				}
				switch title {
				case tr("索引"):
					return fmt.Sprintf("%d", len(tb.Indexes))
				case tr("外键"):
					return fmt.Sprintf("%d", len(tb.Foreigns))
				case tr("触发器"):
					return fmt.Sprintf("%d", len(tb.Triggers))
				}
			}
		}
		return ""
	}
	for _, s := range m.schemas {
		if s.Name != schema {
			continue
		}
		switch title {
		case tr("序列"):
			return fmt.Sprintf("%d", len(s.Sequences))
		case tr("过程与函数"):
			return fmt.Sprintf("%d", len(s.Routines))
		}
	}
	return ""
}

// matches reports whether a row survives the filter (a schema matches when
// its name matches, so a schema can be found by name too).
func (t *treeState) matches(r treeRow) bool {
	q := strings.ToLower(strings.TrimSpace(t.filter))
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(r.Label), q)
}

// toggle opens or closes a schema.
func (t *treeState) toggle(schema string) {
	if t.allOpen {
		t.allOpen = false
		t.open = map[string]bool{}
	}
	if t.open == nil {
		t.open = map[string]bool{}
	}
	t.open[schema] = !t.open[schema]
}

// toggleTable opens or closes a table's columns. The return says whether the
// table's columns were NOT loaded yet: the caller then fetches them (an
// effect) and re-derives the rows when they land. Opening is remembered even
// while the load is in flight, so the branch stays open.
func (t *treeState) toggleTable(schema, table string) (needLoad bool) {
	if t.tablesOpen == nil {
		t.tablesOpen = map[string]bool{}
	}
	key := schema + "\x00" + table
	t.tablesOpen[key] = !t.tablesOpen[key]
	return t.tablesOpen[key]
}

// toggleGroup opens or closes one extra-metadata group (a table's 索引/外键/
// 触发器 or a schema's 序列/过程与函数). The group's data rides the parent's
// lazy fetch, so toggling never hits the server. A schema-level group has an
// empty table; its key carries no empty segment.
func (t *treeState) toggleGroup(schema, table, title string) {
	if t.groupsOpen == nil {
		t.groupsOpen = map[string]bool{}
	}
	key := schema + "\x00" + title
	if table != "" {
		key = schema + "\x00" + table + "\x00" + title
	}
	t.groupsOpen[key] = !t.groupsOpen[key]
}

// setTableColumns stores a table's loaded columns into the catalog node and
// re-derives the rows: the tree reads columns from the catalog, so the fetch
// lands there before the tree can show them.
func (t *treeState) setTableColumns(schemas []schemaNode, schema, table string, cols []dbcore.ColumnInfo, version uint64) {
	t.setTableDetail(schemas, schema, table, colsOutcome{Schema: schema, Table: table, Columns: cols}, version)
}

// setTableDetail stores one table's whole lazy fetch (columns, indexes,
// foreign keys, triggers) into the catalog node and re-derives the rows.
func (t *treeState) setTableDetail(schemas []schemaNode, schema, table string, o colsOutcome, version uint64) {
	for si := range schemas {
		if schemas[si].Name != schema {
			continue
		}
		for ti := range schemas[si].Tables {
			if schemas[si].Tables[ti].Name == table {
				schemas[si].Tables[ti].Columns = o.Columns
				schemas[si].Tables[ti].Indexes = o.Indexes
				schemas[si].Tables[ti].Foreigns = o.Foreigns
				schemas[si].Tables[ti].Triggers = o.Triggers
				schemas[si].Tables[ti].Checks = o.Checks
				schemas[si].Tables[ti].Partitions = o.Partitions
				t.rebuild(schemas, version)
				return
			}
		}
	}
}

// expandAll opens every schema; collapseAll closes them. Both rebuild the
// rows: the tree's structure is the rows, so changing what is open must
// re-derive them or the tree keeps showing the old shape.
func (t *treeState) expandAll() {
	t.allOpen = true
	t.open = map[string]bool{}
}

func (t *treeState) collapseAll() {
	t.allOpen = false
	t.open = map[string]bool{}
}

// setFilter sets the filter and re-derives the rows.
func (t *treeState) setFilter(query string, schemas []schemaNode, version uint64) {
	t.filter = query
	t.rebuild(schemas, version)
}

// objectIcon is the glyph that tells a table from a view at a glance
// (DataGrip's convention: the type is marked in the tree).
func objectIcon(kind treeRowKind) string {
	if kind == treeView {
		return "▥"
	}
	return "▤"
}

// objectKindLabel names the object type for the tooltip and the row.
func objectKindLabel(kind treeRowKind) string {
	switch kind {
	case treeView:
		return tr("视图")
	case treeRoutine:
		return tr("过程/函数")
	case treeIndex:
		return tr("索引")
	case treeFK:
		return tr("外键")
	case treeTrigger:
		return tr("触发器")
	case treeSeq:
		return tr("序列")
	case treeEnumType:
		return tr("枚举类型")
	case treeCheck:
		return tr("检查约束")
	case treePartition:
		return tr("分区")
	}
	return tr("表")
}

// columnIcon marks a column's shape: a key for the PK, a plain mark otherwise.
func columnIcon(col dbcore.ColumnInfo) string {
	if col.IsPrimaryKey {
		return "⚿"
	}
	return "▪"
}

// treeRowLabel is the row's accessible name.
func treeRowLabel(r treeRow) string {
	switch r.Kind {
	case treeSchema:
		return r.Label
	case treeColumn:
		return fmt.Sprintf("%s (%s)", r.Column.Name, r.Column.Type)
	case treeIndex:
		return fmt.Sprintf(tr("索引 %s"), r.Index.Name)
	case treeFK:
		return fmt.Sprintf(tr("外键 %s"), r.Foreign.Name)
	case treeTrigger:
		return fmt.Sprintf(tr("触发器 %s"), r.Trigger.Name)
	case treeSeq:
		return fmt.Sprintf(tr("序列 %s"), r.Sequence.Name)
	case treeEnumType:
		return fmt.Sprintf(tr("枚举类型 %s"), r.Enum.Name)
	case treeCheck:
		return fmt.Sprintf(tr("检查约束 %s"), r.Check.Name)
	case treePartition:
		return fmt.Sprintf(tr("分区 %s"), r.Part.Name)
	case treeRoutine:
		return fmt.Sprintf("%s (%s)", r.Routine.Name, objectKindLabel(r.Kind))
	case treeIndexGroup, treeFKGroup, treeTriggerGroup, treeSeqGroup, treeRoutineGroup,
		treeEnumGroup, treeCheckGroup, treePartitionGroup:
		return r.Label
	default:
		return fmt.Sprintf("%s (%s)", r.Label, objectKindLabel(r.Kind))
	}
}

// treeNode describes a visible row to Viva's Tree: how deep it is, whether it
// has children and shows them, and whether it is the selected one.
func (m *model) treeNode(i int) ui.TreeNode {
	if i < 0 || i >= len(m.tree.rows) {
		return ui.TreeNode{}
	}
	r := m.tree.rows[i]
	return ui.TreeNode{
		Depth:    r.Depth,
		Branch:   r.Branch,
		Expanded: r.Open,
		Selected: m.browseSchema == r.Schema && m.browseTable == r.Table,
	}
}

// renderCatalogTree draws the object tree with its filter box.
//
// The tree's rows live in the model (treeState), so the paint only declares
// what is visible; Viva's Tree draws the chevrons, the indentation and the
// keyboard navigation (Left to the parent, Right to open or into a branch).
func (m *model) renderCatalogTree(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(4).Children(func() {
		// The filter box: it asks the catalog, not the loaded rows.
		ui.Row(c).FillWidth().Gap(4).PadX(8).Items(ui.Center).Children(func() {
			ui.TextField(c, &m.treeFilter, tr("过滤对象"), tr("按表名过滤…")).Grow(1)
			if m.treeFilter != m.tree.filter {
				m.tree.setFilter(m.treeFilter, m.schemas, m.catalogVersion)
			}
			if m.treeFilter != "" {
				if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("清除过滤")).Clicked() {
					m.treeFilter = ""
					m.tree.setFilter("", m.schemas, m.catalogVersion)
				}
			}
		})
		// The tree's own actions: expand/collapse all.
		ui.Row(c).FillWidth().Gap(4).PadX(8).Items(ui.Center).Children(func() {
			if ui.Button(c, tr("展开全部")).Ghost().XSmall().Clicked() {
				c.After(func() {
					m.tree.expandAll()
					m.tree.rebuild(m.schemas, m.catalogVersion)
					m.requestRepaint()
				})
			}
			if ui.Button(c, tr("折叠全部")).Ghost().XSmall().Clicked() {
				c.After(func() {
					m.tree.collapseAll()
					m.tree.rebuild(m.schemas, m.catalogVersion)
					m.requestRepaint()
				})
			}
			ui.Spacer(c)
			ui.Text(c, fmt.Sprintf(tr("%d 个对象"), m.catalogObjectCount())).FontSize(10).Color(theme.MutedForeground)
		})

		if len(m.tree.rows) == 0 {
			if strings.TrimSpace(m.tree.filter) != "" {
				m.emptyState(c, tr("没有匹配的对象。"))
			} else {
				m.emptyState(c, tr("没有可浏览的对象。"))
			}
			return
		}

		// The tree's content callback is declared per paint (Viva keeps the
		// page context in the state and calls it per row), so the row's
		// elements are declared with this paint's context.
		ui.Tree(c, &m.treeUI, len(m.tree.rows), m.treeLabel, func(i int, rowBox ui.Box) {
			m.treeRowContent(c, i, rowBox)
		}).Fill().Grow(1)
		if i, ok := m.treeUI.Toggled(); ok {
			if i >= 0 && i < len(m.tree.rows) {
				r := m.tree.rows[i]
				switch r.Kind {
				case treeSchema:
					schema := r.Schema
					c.After(func() {
						m.tree.toggle(schema)
						m.tree.rebuild(m.schemas, m.catalogVersion)
						m.loadSchemaExtra(schema)
						m.requestRepaint()
					})
				case treeTable, treeView:
					// Opening a table reveals its columns — fetched on the
					// first expansion (DBeaver's lazy navigator), the fetch
					// runs as an effect and the rows re-derive when it lands.
					schema, table := r.Schema, r.Table
					c.After(func() { m.toggleTableColumns(schema, table) })
				case treeIndexGroup, treeFKGroup, treeTriggerGroup, treeSeqGroup, treeRoutineGroup,
					treeEnumGroup, treeCheckGroup, treePartitionGroup:
					schema, table, title := r.Schema, r.Table, r.Label
					c.After(func() {
						m.tree.toggleGroup(schema, table, title)
						m.tree.rebuild(m.schemas, m.catalogVersion)
						m.requestRepaint()
					})
				}
			}
		}
		if i, ok := m.treeUI.Chosen(); ok {
			if act := m.treeChoice(i); act != nil {
				c.After(act)
			}
		}
	})
}

// treeChoice returns the action for a click/Enter on tree row i. Kept separate
// from the paint so the whole route — row kind to action — can be tested
// headlessly; a headless driver's synthetic clicks do not always reach Viva's
// Tree item IDs.
func (m *model) treeChoice(i int) func() {
	if i < 0 || i >= len(m.tree.rows) {
		return nil
	}
	r := m.tree.rows[i]
	switch r.Kind {
	case treeSchema:
		schema := r.Schema
		return func() {
			m.tree.toggle(schema)
			m.tree.rebuild(m.schemas, m.catalogVersion)
			m.loadSchemaExtra(schema)
			m.requestRepaint()
		}
	case treeTable, treeView:
		// A press on the name opens the table AND shows its columns: DBeaver's
		// single click does both. A view is browsable exactly like a table (it
		// is a SELECT), so a click on one must not fall through and do nothing.
		schema, table := r.Schema, r.Table
		return func() {
			m.openTable(schema, table)
			if !m.tree.tablesOpen[schema+"\x00"+table] {
				m.toggleTableColumns(schema, table)
			}
		}
	case treeColumn:
		schema, table, col := r.Schema, r.Table, r.Column.Name
		return func() { m.sortByColumn(schema, table, col) }
	case treeIndexGroup, treeFKGroup, treeTriggerGroup, treeSeqGroup, treeRoutineGroup,
		treeEnumGroup, treeCheckGroup, treePartitionGroup:
		schema, table, title := r.Schema, r.Table, r.Label
		return func() {
			m.tree.toggleGroup(schema, table, title)
			m.tree.rebuild(m.schemas, m.catalogVersion)
			m.requestRepaint()
		}
	}
	return nil
}

// treeLabel names a row for assistive technology.
func (m *model) treeLabel(i int) string {
	if i < 0 || i >= len(m.tree.rows) {
		return ""
	}
	return treeRowLabel(m.tree.rows[i])
}

// treeRowContent declares what is in a row: the icon, the name and the count.
// rowBox is the row as the Tree declared it, carrying the row's identity: the
// right-click menu binds to it (treeRowContext), so a right click anywhere on
// the row opens that object's actions and the row keeps its own hover, click
// and selection semantics.
func (m *model) treeRowContent(c ui.C, i int, rowBox ui.Box) {
	if i < 0 || i >= len(m.tree.rows) {
		return
	}
	r := m.tree.rows[i]
	theme := c.Theme()
	row := ui.Row(c).FillWidth().Gap(6).Items(ui.Center)
	switch r.Kind {
	case treeSchema:
		// A schema's count is how many objects it holds.
		row.Children(func() {
			ui.Text(c, "▦").FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(12).Bold().Grow(1)
			ui.Text(c, m.schemaObjectCount(r.Schema)).FontSize(10).Color(theme.MutedForeground).Mono()
		})
		return
	case treeColumn:
		// A column row: name plus its declared type, dimmer than its table.
		row.Children(func() {
			ui.Text(c, columnIcon(r.Column)).FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Column.Name).FontSize(11).Grow(1)
			ui.Text(c, r.Column.Type).FontSize(10).Color(theme.MutedForeground).Mono()
			if r.Column.Comment != "" {
				ui.Text(c, r.Column.Comment).FontSize(10).Color(theme.MutedForeground)
			}
			if r.Column.IsPrimaryKey {
				ui.Text(c, "PK").FontSize(9).Color(theme.Accent)
			}
		})
		return
	case treeIndexGroup, treeFKGroup, treeTriggerGroup, treeSeqGroup, treeRoutineGroup,
		treeEnumGroup, treeCheckGroup, treePartitionGroup:
		// A group row: a folder glyph and the group's size.
		row.Children(func() {
			ui.Text(c, "▸").FontSize(10).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Muted().Grow(1)
			ui.Text(c, m.treeGroupSize(r.Schema, r.Table, r.Label)).FontSize(10).Color(theme.MutedForeground).Mono()
		})
		return
	case treeIndex:
		row.Children(func() {
			ui.Text(c, treeIndexIcon(r.Index)).FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Grow(1)
			if r.Index.Unique {
				ui.Text(c, "UQ").FontSize(9).Color(theme.Accent)
			}
		})
		return
	case treeFK:
		row.Children(func() {
			ui.Text(c, "⇥").FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Grow(1)
		})
		return
	case treeTrigger:
		row.Children(func() {
			ui.Text(c, "⚡").FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Grow(1)
		})
		return
	case treeSeq:
		row.Children(func() {
			ui.Text(c, "#").FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Grow(1)
		})
		return
	case treeRoutine:
		row.Children(func() {
			ui.Text(c, "ƒ").FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Grow(1)
		})
		m.treeRowContext(c, rowBox, r)
		return
	case treeEnumType:
		row.Children(func() {
			ui.Text(c, "◈").FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Grow(1)
		})
		// An enum type's menu: its definition (DBeaver's "view source" for
		// every object kind) and its name.
		ui.ContextMenu(c, rowBox, func(menu *ui.MenuItems) {
			if menu.Item(tr("查看源码")).Clicked() {
				schema, name := r.Schema, r.Enum.Name
				c.After(func() { m.viewEnumTypeSource(schema, name) })
			}
			if menu.Item(tr("复制名称")).Clicked() {
				c.After(func() { m.copyTableName(r.Enum.Name) })
			}
		})
		return
	case treeCheck:
		row.Children(func() {
			ui.Text(c, "✓").FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Grow(1)
		})
		return
	case treePartition:
		row.Children(func() {
			ui.Text(c, "▦").FontSize(11).Color(theme.MutedForeground)
			ui.Text(c, r.Label).FontSize(11).Grow(1)
		})
		// A partition's menu: its rows (the engine decides whether a
		// partition can be read alone) and its name.
		ui.ContextMenu(c, rowBox, func(menu *ui.MenuItems) {
			if menu.Item(tr("浏览数据")).Clicked() {
				schema, table := r.Schema, r.Table
				name, bound := r.Part.Name, r.Part.Bound
				c.After(func() { m.browsePartition(schema, table, name, bound) })
			}
			if menu.Item(tr("复制名称")).Clicked() {
				c.After(func() { m.copyTableName(r.Part.Name) })
			}
		})
		return
	}
	row.Children(func() {
		ui.Text(c, objectIcon(r.Kind)).FontSize(11).Color(theme.MutedForeground)
		ui.Text(c, r.Label).FontSize(12).Grow(1)
		if r.Comment != "" {
			// The engine's own object comment, dimmed: DBeaver shows it
			// beside the name.
			ui.Text(c, r.Comment).FontSize(10).Color(theme.MutedForeground)
		}
		if r.Rows != "" {
			ui.Text(c, r.Rows).FontSize(10).Color(theme.MutedForeground).Mono()
		}
	})
	m.treeRowContext(c, rowBox, r)
}

// treeRowContext is the right-click menu of an object row: the actions that
// apply to one table (open its data, read its structure, run a query against
// it). The actions live beside the feature that owns them, and they name the
// object they act on.
func (m *model) treeRowContext(c ui.C, row ui.Box, r treeRow) {
	if r.Kind == treeSchema {
		return // a schema has no data of its own
	}
	// A routine's menu: its source is the one thing worth acting on.
	if r.Kind == treeRoutine {
		ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
			if menu.Item(tr("查看源码")).Clicked() {
				schema, name := r.Schema, r.Routine.Name
				c.After(func() { m.viewRoutineSource(schema, name) })
			}
			if menu.Item(tr("复制名称")).Clicked() {
				c.After(func() { m.copyTableName(r.Routine.Name) })
			}
		})
		return
	}
	// A package's menu: its spec and body are the thing worth reading.
	if r.Kind == treePackage {
		ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
			if menu.Item(tr("查看源码")).Clicked() {
				schema, name := r.Schema, r.Package.Name
				c.After(func() { m.viewPackageSource(schema, name) })
			}
			if menu.Item(tr("复制名称")).Clicked() {
				c.After(func() { m.copyTableName(r.Package.Name) })
			}
		})
		return
	}
	// Jobs and synonyms have no source of their own; the name is the handle.
	if r.Kind == treeJob || r.Kind == treeSynonym {
		name := r.Job.Name
		if r.Kind == treeSynonym {
			name = r.Synonym.Name
		}
		ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
			if menu.Item(tr("复制名称")).Clicked() {
				c.After(func() { m.copyTableName(name) })
			}
		})
		return
	}
	// A trigger's menu: its definition (DBeaver's "view trigger source").
	if r.Kind == treeTrigger {
		ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
			if menu.Item(tr("查看源码")).Clicked() {
				schema, name := r.Schema, r.Trigger.Name
				c.After(func() { m.viewObjectSource("trigger", schema, name) })
			}
			if menu.Item(tr("复制名称")).Clicked() {
				c.After(func() { m.copyTableName(r.Trigger.Name) })
			}
		})
		return
	}
	// A view's menu: the data like a table's, plus its CREATE VIEW text.
	if r.Kind == treeView {
		ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
			if menu.Item(tr("打开数据")).Clicked() {
				c.After(func() { m.openTable(r.Schema, r.Table) })
			}
			if menu.Item(tr("查看源码")).Clicked() {
				schema, name := r.Schema, r.Table
				c.After(func() { m.viewObjectSource("view", schema, name) })
			}
			if menu.Item(tr("在新控制台打开 SELECT")).Clicked() {
				c.After(func() {
					m.tab = tabQuery
					m.newConsole()
					stmt := "SELECT *\nFROM " + r.Table + "\nLIMIT 100;"
					m.activeConsole().Text = stmt
					m.setEditorText(stmt)
					m.requestRepaint()
				})
			}
			if menu.Item(tr("复制名称")).Clicked() {
				c.After(func() { m.copyTableName(r.Table) })
			}
		})
		return
	}
	ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
		// Bookmark this table (DBeaver's Favorites). The connection is part
		// of the key, so a same-named table elsewhere stays distinct.
		favLabel := tr("收藏此表")
		if m.isFavorite(m.activeKey, r.Schema, r.Table) {
			favLabel = tr("取消收藏")
		}
		if menu.Item(favLabel).Clicked() {
			c.After(func() { m.toggleFavorite(m.activeKey, r.Schema, r.Table) })
		}
		if menu.Item(tr("打开数据")).Clicked() {
			c.After(func() { m.openTable(r.Schema, r.Table) })
		}
		if menu.Item(tr("查看结构")).Clicked() {
			c.After(func() {
				m.tab = tabStructure
				m.startDetail(r.Schema, r.Table)
			})
		}
		if menu.Item("SELECT 前 100 行").Clicked() {
			c.After(func() {
				m.tab = tabQuery
				m.setEditorText("SELECT * FROM " + r.Table + " LIMIT 100")
				m.executeNow("SELECT * FROM " + r.Table + " LIMIT 100")
			})
		}
		// Open a table's SELECT in a NEW console (DBeaver's "Open SQL
		// console for table"), leaving the console being typed intact.
		if menu.Item(tr("在新控制台打开 SELECT")).Clicked() {
			c.After(func() {
				m.tab = tabQuery
				m.newConsole()
				stmt := "SELECT *\nFROM " + r.Table + "\nLIMIT 100;"
				m.activeConsole().Text = stmt
				m.setEditorText(stmt)
				m.requestRepaint()
			})
		}
		if menu.Item(tr("复制表名")).Clicked() {
			c.After(func() { m.copyTableName(r.Table) })
		}
		// Rename: a schema change, so it goes through its own preview +
		// two-step confirmation rather than an inline prompt.
		if menu.Item(tr("重命名…")).Clicked() {
			c.After(func() { m.openTableRename(r.Schema, r.Table) })
		}
		// Generate SQL (DBeaver's most-used context group): the statement
		// skeletons for this table, written into a NEW console so the one
		// being typed into is not disturbed.
		if menu.Item(tr("生成 SQL ▸")).Clicked() {
			// handled below as a nested group
		}
		if menu.Item(tr("生成 SELECT")).Clicked() {
			c.After(func() { m.generateSQL(genSelect, r.Schema, r.Table) })
		}
		if menu.Item(tr("生成 INSERT")).Clicked() {
			c.After(func() { m.generateSQL(genInsert, r.Schema, r.Table) })
		}
		// The data-bearing variant: the browse page's rows serialized as
		// INSERTs (DBeaver's "SQL INSERT" generation with data). What lands
		// is what the data tab holds — the first browse page.
		if menu.Item(tr("生成全部 INSERT（含数据）")).Clicked() {
			c.After(func() { m.generateInsertsFromBrowse(r.Schema, r.Table) })
		}
		if menu.Item(tr("生成 UPDATE")).Clicked() {
			c.After(func() { m.generateSQL(genUpdate, r.Schema, r.Table) })
		}
		if menu.Item(tr("生成 DELETE")).Clicked() {
			c.After(func() { m.generateSQL(genDelete, r.Schema, r.Table) })
		}
		if menu.Item(tr("生成 DDL")).Clicked() {
			c.After(func() { m.generateSQL(genDDL, r.Schema, r.Table) })
		}
		// Maintenance (DBeaver's Tools group): the statements this engine
		// was checked against, run through the write guard. TRUNCATE asks
		// twice — one misclick must not empty a table. The engine comes
		// from the connection: the tree row's kind is an object kind.
		if conn := m.activeConn(); conn != nil {
			for _, action := range maintenanceActions(conn.Profile.Kind) {
				action := action
				label := action.Label
				if action.Destructive {
					label += " ⚠"
				}
				if menu.Item(label).Clicked() {
					c.After(func() { m.runMaintenance(action, r.Schema, r.Table) })
				}
			}
		}
	})
}

// genKind is what Generate SQL writes.
type genKind int

const (
	genSelect genKind = iota
	genInsert
	genUpdate
	genDelete
	genDDL
)

// tableColumnsOf fetches the catalog node's columns (lazy-loaded ones only);
// ok is false when they are not loaded yet.
func (m *model) tableColumnsOf(schema, table string) ([]dbcore.ColumnInfo, bool) {
	for _, s := range m.schemas {
		if s.Name != schema {
			continue
		}
		for _, tb := range s.Tables {
			if tb.Name == table {
				return tb.Columns, tb.Columns != nil
			}
		}
	}
	return nil, false
}

// generateSQL writes a statement skeleton for one table into a new console
// (DBeaver's Generate SQL: the statement lands in the editor, never runs).
// Column-aware when the navigator has the table's columns; a plain skeleton
// when it does not (fetching columns here would block the window thread).
func (m *model) generateSQL(kind genKind, schema, table string) {
	cols, ok := m.tableColumnsOf(schema, table)
	m.tab = tabQuery
	m.newConsole()
	ed := m.activeConsole()
	var text string
	switch kind {
	case genSelect:
		if ok {
			names := make([]string, len(cols))
			for i, c := range cols {
				names[i] = c.Name
			}
			text = "SELECT " + strings.Join(names, ", ") + "\nFROM " + table + "\nLIMIT 100;"
		} else {
			text = "SELECT *\nFROM " + table + "\nLIMIT 100;"
		}
	case genInsert:
		if ok && len(cols) > 0 {
			names := make([]string, len(cols))
			marks := make([]string, len(cols))
			for i, c := range cols {
				names[i] = c.Name
				marks[i] = "?"
				_ = c
			}
			text = "INSERT INTO " + table + " (" + strings.Join(names, ", ") + ")\nVALUES (" + strings.Join(marks, ", ") + ");"
		} else {
			text = "INSERT INTO " + table + " (column, ...)\nVALUES (?, ...);"
		}
	case genUpdate:
		if ok && len(cols) > 0 {
			sets := make([]string, len(cols))
			for i, c := range cols {
				sets[i] = c.Name + " = ?"
			}
			pk := "id"
			for _, c := range cols {
				if c.IsPrimaryKey {
					pk = c.Name
					break
				}
			}
			text = "UPDATE " + table + "\nSET " + strings.Join(sets, ", ") + "\nWHERE " + pk + " = ?;"
		} else {
			text = "UPDATE " + table + "\nSET column = ?\nWHERE id = ?;"
		}
	case genDelete:
		pk := "id"
		if ok {
			for _, c := range cols {
				if c.IsPrimaryKey {
					pk = c.Name
					break
				}
			}
		}
		text = "DELETE FROM " + table + "\nWHERE " + pk + " = ?;"
	case genDDL:
		// The DDL lives in the structure tab's fetch; pull it from there when
		// present, otherwise point the user at 查看结构.
		if m.detail != nil && m.tabDetailTable == table && m.detail.DDL != "" {
			text = m.detail.DDL
		} else {
			text = "-- " + table + tr(" 的 DDL 在「结构」页签；右键 → 查看结构 即可查看。")
			m.startDetail(schema, table)
		}
	}
	ed.Text = text
	m.setEditorText(text)
	m.requestRepaint()
}

// theme returns the current theme (the tree's row content needs it outside
// the paint closure).
func (m *model) theme() ui.Theme {
	if m.lastTheme != nil {
		return *m.lastTheme
	}
	return ui.Theme{}
}

// catalogObjectCount is how many objects the catalog holds in all.
func (m *model) catalogObjectCount() int {
	n := 0
	for _, s := range m.schemas {
		n += len(s.Tables)
	}
	return n
}

// schemaObjectCount is how many objects one schema holds.
func (m *model) schemaObjectCount(schema string) string {
	for _, s := range m.schemas {
		if s.Name == schema {
			return fmt.Sprintf("%d", len(s.Tables))
		}
	}
	return ""
}
