package main

// partition_test.go — browsing a partition's rows: the engine decides how
// they are reached, and an engine that cannot reach one alone says so.

import (
	"strings"
	"testing"
)

func TestPlanPartitionBrowsePerEngine(t *testing.T) {
	// PostgreSQL's partitions are child tables: the partition's name is the
	// table to read.
	plan := planPartitionBrowse("app", "events", "events_2024", "FOR VALUES FROM ('2024-01-01')", "postgresql")
	if plan.Kind != partitionBrowseTable {
		t.Fatalf("kind = %v", plan.Kind)
	}
	if plan.Table != "events_2024" {
		t.Fatalf("table = %q", plan.Table)
	}

	// MySQL's partitions are slices of the table: the clause names them.
	plan = planPartitionBrowse("app", "events", "p2024", "2024", "mysql")
	if plan.Kind != partitionBrowseClause {
		t.Fatalf("kind = %v", plan.Kind)
	}
	if plan.Table != "events" {
		t.Fatalf("table = %q", plan.Table)
	}

	// The engines whose partitions cannot be read alone say so.
	for _, kind := range []string{"oracle", "mssql", "sqlite"} {
		plan = planPartitionBrowse("app", "events", "p1", "", kind)
		if plan.Kind != partitionBrowseUnsupported {
			t.Fatalf("%s: kind = %v", kind, plan.Kind)
		}
	}
}

func TestPartitionBrowseSQL(t *testing.T) {
	// MySQL reads the slice with the partition clause.
	plan := planPartitionBrowse("app", "events", "p2024", "2024", "mysql")
	stmt := partitionBrowseSQL(plan, "mysql")
	// Backticks through and through: a live 8.4 ran PARTITION (`p2024`) and
	// rejected the double-quoted form with ERROR 1064 (measured on a range-
	// partitioned table).
	if !strings.Contains(stmt, "FROM `app`.`events` PARTITION (`p2024`)") {
		t.Fatalf("stmt = %q", stmt)
	}
	// PostgreSQL's partition is a table: the browse path reads it, so there
	// is no statement of its own.
	plan = planPartitionBrowse("app", "events", "events_2024", "", "postgresql")
	if stmt := partitionBrowseSQL(plan, "postgresql"); stmt != "" {
		t.Fatalf("stmt = %q", stmt)
	}
	// An engine that cannot separate a partition produces no statement.
	plan = planPartitionBrowse("app", "events", "p1", "", "oracle")
	if stmt := partitionBrowseSQL(plan, "oracle"); stmt != "" {
		t.Fatalf("stmt = %q", stmt)
	}
}

func TestPartitionBrowseHintNamesTheShape(t *testing.T) {
	// Each engine's hint says what its partitions are.
	hint := partitionBrowseHint("postgresql")
	if hint == "" {
		t.Fatal("no hint for PostgreSQL")
	}
	hint = partitionBrowseHint("mysql")
	if hint == "" {
		t.Fatal("no hint for MySQL")
	}
	hint = partitionBrowseHint("oracle")
	if hint == "" {
		t.Fatal("no hint for Oracle")
	}
}

func TestPartitionBrowseClausesTheParentTable(t *testing.T) {
	// The clause shape reads the parent's rows, so the plan must keep the
	// parent's name (not the partition's).
	plan := planPartitionBrowse("app", "events", "p2024", "", "mysql")
	if plan.Table != "events" || plan.Partition != "p2024" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Schema != "app" {
		t.Fatalf("schema = %q", plan.Schema)
	}
}
