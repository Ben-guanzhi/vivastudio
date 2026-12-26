package main

// partition_ui.go — browsing a partition's rows.
//
// A partition is not the same thing in every engine: in PostgreSQL it is an
// ordinary child table, so its rows are browsed like a table's; in MySQL it
// is a slice of the table, reachable only through the partition clause; in
// Oracle and SQL Server the rows live in the table and are told apart by the
// partition's boundary.
//
// So the partition's browse action is a statement per engine, and the tree
// says so when the engine has no way to reach a partition alone.

import (
	"fmt"
	"unicode"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/ui"
)

// partitionBrowseKind is how a partition's rows are reached.
type partitionBrowseKind int

const (
	// partitionBrowseTable: the partition is a table of its own (the
	// PostgreSQL shape) — its rows are browsed like a table's.
	partitionBrowseTable partitionBrowseKind = iota
	// partitionBrowseClause: the rows live in the table and are selected by
	// the engine's partition clause (MySQL).
	partitionBrowseClause
	// partitionBrowseUnsupported: the engine cannot show one partition alone.
	partitionBrowseUnsupported
)

// partitionBrowse describes how one partition's rows are reached.
type partitionBrowse struct {
	Kind partitionBrowseKind
	// Table is the table to browse (the partition's own name for the table
	// shape, the parent's name for the clause shape).
	Table string
	// Schema is the schema the table lives in.
	Schema string
	// Partition is the partition's name.
	Partition string
	// Bound is the partition's boundary, when the engine reports one.
	Bound string
}

// planPartitionBrowse decides how a partition's rows are reached, per engine.
func planPartitionBrowse(schema, table, partition, bound, dialect string) partitionBrowse {
	engine := kernelKind(dialect)
	plan := partitionBrowse{
		Table: table, Schema: schema, Partition: partition, Bound: bound,
	}
	switch engine {
	case string(dbcore.KindPostgres):
		// PostgreSQL's partitions are child tables: the partition's name IS
		// the table to read.
		plan.Kind = partitionBrowseTable
		plan.Table = partition
	case string(dbcore.KindMySQL), string(dbcore.KindDM):
		// MySQL and DM8 both reach a partition through the PARTITION (p)
		// clause. DM's spelling was verified on a live 20241022 instance:
		// SELECT ... FROM t PARTITION (p1) returned only that partition's row.
		plan.Kind = partitionBrowseClause
	default:
		// Oracle's partitions live in the table and are told apart by the
		// boundary; SQL Server's by the partition function. Neither can be
		// read alone without the engine's own syntax. The declarative
		// capability table states which engines can reach one partition.
		if !engineSupports(dialect, capPartitionBrowse) {
			plan.Kind = partitionBrowseUnsupported
		}
	}
	return plan
}

// partitionBrowseSQL renders the statement that reads one partition's rows.
//
// It is empty for the engines whose partitions cannot be read alone — the
// tree then says what to do instead.
func partitionBrowseSQL(plan partitionBrowse, dialect string) string {
	if plan.Kind == partitionBrowseUnsupported {
		return ""
	}
	if plan.Kind == partitionBrowseTable {
		// The partition is a table: the generic browse path reads it.
		return ""
	}
	// MySQL names the slice as an identifier; DM8 rejects a quoted partition
	// name (-2629 on a live 20241022 instance) and needs the bare name. A
	// partition name comes from the catalog, but keep it a safe bare token.
	part := designerIdent(plan.Partition, dialect)
	if kernelKind(dialect) == string(dbcore.KindDM) && bareIdent(plan.Partition) {
		part = plan.Partition
	}
	table := designerTableName(plan.Schema, plan.Table, dialect)
	return fmt.Sprintf("SELECT * FROM %s PARTITION (%s);", table, part)
}

// bareIdent reports whether s is safe to place in SQL without quoting: only
// letters, digits and underscores, starting with a letter or underscore.
func bareIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if unicode.IsLetter(r) || r == '_' || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

// partitionBrowseHint explains what a partition's rows need, for the tree's
// menu and for the console's note.
func partitionBrowseHint(dialect string) string {
	switch kernelKind(dialect) {
	case string(dbcore.KindPostgres):
		return tr("PostgreSQL 的分区是子表，可直接浏览其数据。")
	case string(dbcore.KindMySQL):
		return tr("MySQL 的分区是表的一部分，用分区子句读取。")
	case string(dbcore.KindDM):
		return tr("DM8 的分区用 PARTITION 子句读取，已在真机验证。")
	default:
		return tr("此引擎无法单独读取一个分区的数据。")
	}
}

// browsePartition opens one partition's rows.
//
// The engine decides how they are reached: a partition that is a table of its
// own is browsed like a table (the whole grid: sorting, filtering, paging);
// a partition that is a slice of a table is read with the engine's partition
// clause; an engine that cannot separate a partition says so instead of
// showing the parent table's rows under the partition's name.
func (m *model) browsePartition(schema, table, partition, bound string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	dialect := conn.Profile.Kind
	plan := planPartitionBrowse(schema, table, partition, bound, dialect)
	switch plan.Kind {
	case partitionBrowseTable:
		// The partition is a table: browse it like one.
		m.tab = tabData
		m.browseSort = nil
		m.browseAfter = nil
		m.startBrowse(plan.Schema, plan.Table, 1)
		m.requestRepaint()
	case partitionBrowseClause:
		// The rows live in the table and are told apart by the partition
		// clause: the statement goes to the console and runs.
		stmt := partitionBrowseSQL(plan, dialect)
		if stmt == "" {
			return
		}
		m.tab = tabQuery
		m.newConsole()
		m.activeConsole().Text = stmt
		m.setEditorText(stmt)
		m.executeNow(stmt)
		m.requestRepaint()
	default:
		// The engine cannot show one partition alone: say so rather than
		// passing the parent's rows off as the partition's.
		m.toast.Show(tr("无法浏览分区"), partitionBrowseHint(dialect), ui.ToastWarning)
		m.requestRepaint()
	}
}
