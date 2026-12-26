package main

// comment_test.go — the object-comment editor's DDL: each engine stores a
// comment in its own way, and an engine that cannot stores nothing at all.

import (
	"strings"
	"testing"
)

func TestSetCommentDDLPerEngine(t *testing.T) {
	table := commentTarget{Kind: "table", Schema: "app", Name: "users"}
	column := commentTarget{Kind: "column", Schema: "app", Name: "users", Column: "email"}

	// PostgreSQL: COMMENT ON TABLE / COLUMN.
	stmt, err := setCommentDDL(table, "the users", "postgresql")
	if err != nil {
		t.Fatalf("postgres table: %v", err)
	}
	if stmt != `COMMENT ON TABLE "app"."users" IS 'the users';` {
		t.Fatalf("postgres table: %q", stmt)
	}
	stmt, err = setCommentDDL(column, "the mail", "postgresql")
	if err != nil {
		t.Fatalf("postgres column: %v", err)
	}
	if stmt != `COMMENT ON COLUMN "app"."users"."email" IS 'the mail';` {
		t.Fatalf("postgres column: %q", stmt)
	}

	// Oracle spells it the same way.
	stmt, err = setCommentDDL(table, "the users", "oracle")
	if err != nil {
		t.Fatalf("oracle: %v", err)
	}
	if !strings.HasPrefix(stmt, "COMMENT ON TABLE") {
		t.Fatalf("oracle: %q", stmt)
	}

	// DuckDB uses the same COMMENT ON spelling (probed 2026-12-26, read back
	// through duckdb_tables() / duckdb_columns()).
	stmt, err = setCommentDDL(table, "the users", "duckdb")
	if err != nil {
		t.Fatalf("duckdb: %v", err)
	}
	if stmt != `COMMENT ON TABLE "app"."users" IS 'the users';` {
		t.Fatalf("duckdb table: %q", stmt)
	}
	stmt, err = clearCommentDDL(column, "duckdb")
	if err != nil || !strings.Contains(stmt, `COMMENT ON COLUMN "app"."users"."email" IS ''`) {
		t.Fatalf("duckdb clear: %q err=%v", stmt, err)
	}

	// SQL Server keeps it in an extended property.
	stmt, err = setCommentDDL(table, "the users", "mssql")
	if err != nil {
		t.Fatalf("mssql: %v", err)
	}
	if !strings.Contains(stmt, "sp_addextendedproperty") || !strings.Contains(stmt, "MS_Description") {
		t.Fatalf("mssql: %q", stmt)
	}
	if !strings.Contains(stmt, "'the users'") {
		t.Fatalf("mssql value: %q", stmt)
	}
}

func TestSetCommentDDLEscapesTheText(t *testing.T) {
	table := commentTarget{Kind: "table", Schema: "app", Name: "users"}
	stmt, err := setCommentDDL(table, "it's the users", "postgresql")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.Contains(stmt, "'it''s the users'") {
		t.Fatalf("stmt = %q", stmt)
	}
}

func TestSetCommentDDLRefusesWhatTheEngineCannotDo(t *testing.T) {
	table := commentTarget{Kind: "table", Schema: "app", Name: "users"}
	// SQLite has no comments at all.
	if _, err := setCommentDDL(table, "x", "sqlite"); err == nil {
		t.Fatal("SQLite accepted a comment statement")
	}
	// MySQL has a one-line ALTER for both table and column comments —
	// verified on a live 8.4 instance. The previous client wrongly refused
	// them as needing a table rebuild; see mysql_comment_test.go for the
	// statements and the column-type guard.
	// (The refusal table is now SQLite only.)
	// A nameless object is refused.
	if _, err := setCommentDDL(commentTarget{Kind: "table"}, "x", "postgresql"); err == nil {
		t.Fatal("a nameless object was accepted")
	}
	// A column comment without a column is refused.
	if _, err := setCommentDDL(commentTarget{Kind: "column", Name: "t"}, "x", "postgresql"); err == nil {
		t.Fatal("a column comment without a column was accepted")
	}
}

func TestClearCommentDDL(t *testing.T) {
	table := commentTarget{Kind: "table", Schema: "app", Name: "users"}
	// PostgreSQL and Oracle clear it with an empty string.
	stmt, err := clearCommentDDL(table, "postgresql")
	if err != nil {
		t.Fatalf("postgres: %v", err)
	}
	if !strings.Contains(stmt, "IS ''") {
		t.Fatalf("postgres: %q", stmt)
	}
	// SQL Server drops the extended property.
	stmt, err = clearCommentDDL(table, "mssql")
	if err != nil {
		t.Fatalf("mssql: %v", err)
	}
	if !strings.Contains(stmt, "sp_dropextendedproperty") {
		t.Fatalf("mssql: %q", stmt)
	}
	// An engine without comments cannot clear them either.
	if _, err := clearCommentDDL(table, "sqlite"); err == nil {
		t.Fatal("SQLite accepted a clear statement")
	}
}

func TestCommentSupported(t *testing.T) {
	if !commentSupported("postgresql", "table") {
		t.Fatal("PostgreSQL cannot store a table comment")
	}
	if !commentSupported("mssql", "column") {
		t.Fatal("SQL Server cannot store a column comment")
	}
	if commentSupported("sqlite", "table") {
		t.Fatal("SQLite can store a comment")
	}
}

func TestKernelKindNormalizesEngineNames(t *testing.T) {
	// The engine name the user typed and the kernel's kind are the same
	// engine: "postgresql" and "postgres" both mean PostgreSQL, and
	// "mariadb" speaks the MySQL protocol.
	if kernelKind("postgresql") != "postgres" {
		t.Fatalf("kind = %q", kernelKind("postgresql"))
	}
	if kernelKind("mariadb") != "mysql" {
		t.Fatalf("kind = %q", kernelKind("mariadb"))
	}
	// An unknown name is lower-cased and trimmed, so a generator's default
	// branch still applies.
	if kernelKind("  DB2 ") != "db2" {
		t.Fatalf("kind = %q", kernelKind("  DB2 "))
	}
}
