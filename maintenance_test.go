package main

// maintenance_test.go — the per-engine action lists and the two-step guard
// for the destructive ones.

import (
	"strings"
	"testing"
)

func TestMaintenanceActionsPerEngine(t *testing.T) {
	dm := maintenanceActions("dm")
	var hasStat, hasTruncate, hasVacuum bool
	for _, a := range dm {
		switch a.Label {
		case tr("收集统计信息"):
			hasStat = true
		case tr("清空表 (TRUNCATE)"):
			hasTruncate = true
		case tr("清理空间 (VACUUM)"):
			hasVacuum = true
		}
	}
	if !hasStat || !hasTruncate {
		t.Fatalf("dm actions = %+v", dm)
	}
	if hasVacuum {
		t.Fatal("DM8 offers VACUUM although the live container rejected it")
	}
	// The DM statistics statement is the verified procedure, not ANALYZE.
	for _, a := range dm {
		if a.Label == tr("收集统计信息") {
			stmt, ok := a.Build("SYSDBA", "Viva_Users")
			if !ok || !strings.Contains(stmt, "SP_TAB_STAT_INIT('SYSDBA', 'VIVA_USERS')") {
				t.Fatalf("dm stats statement = %q", stmt)
			}
		}
	}
	// PostgreSQL gets ANALYZE and VACUUM; MySQL gets OPTIMIZE.
	pg := maintenanceActions("postgresql")
	var pgAnalyze, pgVacuum bool
	for _, a := range pg {
		stmt, _ := a.Build("public", "users")
		if strings.HasPrefix(stmt, "ANALYZE ") {
			pgAnalyze = true
		}
		if strings.HasPrefix(stmt, "VACUUM") {
			pgVacuum = true
		}
	}
	if !pgAnalyze || !pgVacuum {
		t.Fatalf("postgresql actions missing ANALYZE/VACUUM")
	}
	my := maintenanceActions("mysql")
	var myOptimize bool
	for _, a := range my {
		if stmt, _ := a.Build("", "users"); strings.HasPrefix(stmt, "OPTIMIZE TABLE") {
			myOptimize = true
		}
	}
	if !myOptimize {
		t.Fatal("mysql has no OPTIMIZE")
	}
	// SQLite gets REINDEX with the bare form on the database.
	sq := maintenanceActions("sqlite")
	var reindex string
	for _, a := range sq {
		if a.Label == tr("重建索引") {
			reindex, _ = a.Build("", "")
		}
	}
	if reindex != "REINDEX" {
		t.Fatalf("sqlite REINDEX = %q", reindex)
	}
	// SQLite and KV: no actions at all.
	if maintenanceSupported("redis") || maintenanceSupported("nosuch") {
		t.Fatal("an engine without recipes reports maintenance support")
	}
}

func TestMaintenanceQuoteSurvivesAQuotedName(t *testing.T) {
	for _, a := range maintenanceActions("dm") {
		if a.Label != tr("收集统计信息") {
			continue
		}
		stmt, ok := a.Build("SYSDBA", "evil'table")
		if !ok {
			t.Fatal("no statement")
		}
		if !strings.Contains(stmt, "'EVIL''TABLE'") {
			t.Fatalf("quote not escaped: %q", stmt)
		}
	}
}

func TestConfirmDestructiveTwoSteps(t *testing.T) {
	m := newTestModel(t)
	if m.confirmDestructive("TRUNCATE users") {
		t.Fatal("the first click confirmed")
	}
	if m.pendingDestructive != "TRUNCATE users" {
		t.Fatalf("pending = %q", m.pendingDestructive)
	}
	if !m.confirmDestructive("TRUNCATE users") {
		t.Fatal("the second click did not confirm")
	}
	if m.pendingDestructive != "" {
		t.Fatalf("pending not cleared: %q", m.pendingDestructive)
	}
	// A different action does not inherit the confirmation.
	if m.confirmDestructive("TRUNCATE orders") {
		t.Fatal("a mismatched label confirmed")
	}
}
