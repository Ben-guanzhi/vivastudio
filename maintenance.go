package main

// maintenance.go — the per-engine maintenance actions DBeaver puts under the
// table's Tools menu: vacuuming, analyzing, optimizing, reindexing,
// truncating. Each action names the engines it was checked against; an
// engine without a recipe simply does not offer the item, rather than
// showing one that fails on the server.
//
// The statements run through executeNow, so the write guard sees them: a
// no-WHERE guard does not apply, but the destructive ones (TRUNCATE) ride
// the same confirmation the designer's DROP does.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// maintenanceAction is one runnable maintenance statement.
type maintenanceAction struct {
	Label string
	// Build renders the statement for one table; ok=false hides the action
	// for engines whose statement needs more than a table name.
	Build func(schema, table string) (string, bool)
	// Destructive actions empty the table and say so in the menu.
	Destructive bool
	// Engines lists the kinds the action was checked against.
	Engines map[string]bool
}

// maintenanceActions returns the actions for one engine, in menu order. An
// engine with no actions gets an empty list and the UI hides the menu.
func maintenanceActions(kind string) []maintenanceAction {
	k := kernelKind(kind)
	var out []maintenanceAction
	for _, a := range allMaintenanceActions(k) {
		if a.Engines[k] {
			out = append(out, a)
		}
	}
	return out
}

// maintenanceSupported reports whether the engine offers any maintenance.
func maintenanceSupported(kind string) bool {
	return engineSupports(kind, capMaintenance)
}

// allMaintenanceActions lists every action with its engine evidence. The
// DM8 row was settled by a live 20241022 container: SP_TAB_STAT_INIT works,
// and ANALYZE/VACUUM/OPTIMIZE/REINDEX/CHECK are not DM syntax.
// allMaintenanceActions lists every action with its engine evidence. It takes the
// engine because the statement it builds has to quote identifiers that engine's
// way: a live MySQL 8.4 reads a double-quoted name as a string, so
// TRUNCATE TABLE "orders" there is a syntax error rather than a truncation.
func allMaintenanceActions(kind string) []maintenanceAction {
	return []maintenanceAction{
		{
			Label: tr("收集统计信息"),
			Build: func(schema, table string) (string, bool) {
				return "ANALYZE " + designerTableName(schema, table, kind), true
			},
			Engines: map[string]bool{"postgres": true, "mysql": true, "duckdb": true},
		},
		{
			Label: tr("收集统计信息"),
			Build: func(schema, table string) (string, bool) {
				s := schema
				if s == "" {
					s = "SYSDBA"
				}
				return "CALL SP_TAB_STAT_INIT(" + sqlStringLiteralUpper(s) + ", " +
					sqlStringLiteralUpper(table) + ")", true
			},
			Engines: map[string]bool{"dm": true},
		},
		{
			Label: tr("优化表"),
			Build: func(schema, table string) (string, bool) {
				return "OPTIMIZE TABLE " + designerTableName(schema, table, kind), true
			},
			Engines: map[string]bool{"mysql": true},
		},
		{
			Label: tr("重建索引"),
			Build: func(schema, table string) (string, bool) {
				if table == "" {
					return "REINDEX", true
				}
				return "REINDEX " + designerTableName(schema, table, kind), true
			},
			Engines: map[string]bool{"sqlite": true},
		},
		{
			Label: tr("清理空间 (VACUUM)"),
			Build: func(schema, table string) (string, bool) {
				return "VACUUM", true
			},
			Engines: map[string]bool{"postgres": true, "sqlite": true, "duckdb": true},
		},
		{
			Label: tr("清空表 (TRUNCATE)"),
			Build: func(schema, table string) (string, bool) {
				return "TRUNCATE TABLE " + designerTableName(schema, table, kind), true
			},
			Destructive: true,
			// Keys are kernelKind spellings: "postgresql" never matched
			// (kernelKind normalizes it to "postgres"), so PostgreSQL's
			// TRUNCATE item was silently absent from the Tools menu.
			Engines: map[string]bool{"postgres": true, "mysql": true,
				"sqlite": true, "dm": true, "oracle": true, "mssql": true, "duckdb": true},
		},
	}
}

// sqlStringLiteralUpper quotes a literal upper-cased: DM8's statistics
// procedure takes schema and table as upper-case strings (its dictionary is
// upper-case, verified on the live container).
func sqlStringLiteralUpper(s string) string {
	return "'" + strings.ToUpper(strings.ReplaceAll(s, "'", "''")) + "'"
}

// runMaintenance executes one action on one table through the same path the
// designer uses: the write guard, the history and the messages all apply.
func (m *model) runMaintenance(action maintenanceAction, schema, table string) {
	stmt, ok := action.Build(schema, table)
	if !ok || stmt == "" {
		m.toast.Show(tr("无法生成维护语句"), action.Label, ui.ToastError)
		return
	}
	if action.Destructive {
		// The destructive confirmation: the toast asks, the second invocation
		// carries the ack, exactly like the designer's two-step drop.
		if !m.confirmDestructive(action.Label + " " + table) {
			return
		}
	}
	m.executeNow(stmt)
	m.toast.Show(tr("维护语句已执行"), stmt, ui.ToastSuccess)
}

// confirmDestructive is the two-step guard for actions that empty a table.
// The pending label is remembered; pressing the same action again within the
// dialog confirms it.
func (m *model) confirmDestructive(label string) bool {
	if m.pendingDestructive == label {
		m.pendingDestructive = ""
		return true
	}
	m.pendingDestructive = label
	m.toast.Show(tr("再次点击确认"), label+tr(" 将清空表内全部数据"), ui.ToastWarning)
	m.requestRepaint()
	return false
}
