package main

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func strptr(s string) *string { return &s }

func basicColumns() []dbcore.ColumnInfo {
	return []dbcore.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
		{Name: "name", Type: "TEXT", Nullable: true, Default: strptr("'anon'")},
	}
}

func TestDesignerDraftFromColumns(t *testing.T) {
	cols := basicColumns()
	got := draftFromColumns(cols)
	if len(got) != 2 {
		t.Fatalf("draft len = %d, want 2", len(got))
	}
	if got[0].Name != "id" || got[0].Type != "INTEGER" || !got[0].IsPrimaryKey {
		t.Errorf("draft[0] = %+v", got[0])
	}
	if got[0].Default != "" {
		t.Errorf("nil Default should become empty string, got %q", got[0].Default)
	}
	if got[1].Default != "'anon'" || !got[1].Nullable {
		t.Errorf("draft[1] = %+v", got[1])
	}
	// Mutating the draft must not mutate the source ColumnInfo values.
	got[1].Default = "changed"
	if *cols[1].Default != "'anon'" {
		t.Error("draftFromColumns aliased the source Default pointer")
	}
}

func TestDesignerDDLNoChange(t *testing.T) {
	orig := basicColumns()
	draft := draftFromColumns(orig)
	got, err := designerDDL("public", "users", orig, draft, "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	if got != "-- 没有变更" {
		t.Fatalf("got %q, want no-change marker", got)
	}
}

func TestDesignerDDLAddColumn(t *testing.T) {
	orig := basicColumns()
	draft := append(draftFromColumns(orig), colDraft{
		Name: "age", Type: "INTEGER", Nullable: false, Default: "0",
	})
	got, err := designerDDL("public", "users", orig, draft, "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `ALTER TABLE "public"."users" ADD COLUMN "age" INTEGER NOT NULL DEFAULT '0';`) {
		t.Fatalf("missing ADD COLUMN statement:\n%s", got)
	}
	if strings.Contains(got, "删除") {
		t.Errorf("unexpected removal in:\n%s", got)
	}
}

func TestDesignerDDLChangeType(t *testing.T) {
	orig := basicColumns()
	draft := draftFromColumns(orig)
	draft[1].Type = "VARCHAR(200)"
	got, err := designerDDL("public", "users", orig, draft, "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	// The nullable draft rides a second action on the same ALTER: PostgreSQL
	// preserves nullability through a bare TYPE change (live-measured), so the
	// statement must say DROP NOT NULL or the preview would silently not mean
	// what the draft says.
	// No nullability FLIP here (basicColumns keeps name nullable), so the
	// statement is the bare type change: PostgreSQL preserves the flag, and the
	// flip-only rule (see designerModifyStmt) emits no redundant clause. A real
	// flip is exercised by TestDesignerModifyStmt and the live designer test.
	if !strings.Contains(got,
		`ALTER TABLE "public"."users" ALTER COLUMN "name" TYPE VARCHAR(200);`) {
		t.Fatalf("missing ALTER COLUMN TYPE:\n%s", got)
	}
	// Unknown dialect falls back to the bare PG-style TYPE change: the PG
	// nullability action is measured for PostgreSQL, not for whatever engine this
	// is, so it is not emitted there (a wrong clause would break an otherwise
	// working statement).
	got2, err := designerDDL("public", "users", orig, draft, "some-unknown-engine")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got2, `ALTER COLUMN "name" TYPE VARCHAR(200);`) {
		t.Errorf("unknown dialect lost the PG-style fallback:\n%s", got2)
	}
	if strings.Contains(got2, "NOT NULL") {
		t.Errorf("unknown dialect got an unmeasured nullability action:\n%s", got2)
	}
}

func TestDesignerDDLRemoveColumn(t *testing.T) {
	orig := basicColumns()
	draft := draftFromColumns(orig)[:1]
	got, err := designerDDL("public", "users", orig, draft, "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "-- 已删除列 name（不会生成 DROP，避免误删数据）") {
		t.Fatalf("missing removal comment:\n%s", got)
	}
	if strings.Contains(got, "DROP TABLE") || strings.Contains(got, "DROP COLUMN") {
		t.Errorf("must never emit a DROP statement:\n%s", got)
	}
}

func TestDesignerDDLEmptyNameOrType(t *testing.T) {
	orig := basicColumns()

	draft := draftFromColumns(orig)
	draft[0].Name = ""
	if _, err := designerDDL("public", "users", orig, draft, "postgresql"); err == nil {
		t.Error("empty name should return an error")
	}

	draft = draftFromColumns(orig)
	draft[1].Type = ""
	if _, err := designerDDL("public", "users", orig, draft, "postgresql"); err == nil {
		t.Error("empty type should return an error")
	}
}

func TestDesignerDDLSQLiteRebuild(t *testing.T) {
	orig := basicColumns()
	draft := draftFromColumns(orig)
	draft[1].Type = "VARCHAR(50)"
	got, err := designerDDL("", "users", orig, draft, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "-- SQLite 不支持在线改列类型：需重建表") {
		t.Fatalf("missing SQLite rebuild note:\n%s", got)
	}
	if !strings.Contains(got, `CREATE TABLE "users" (`) {
		t.Errorf("missing CREATE TABLE rebuild:\n%s", got)
	}
	if !strings.Contains(got, `"id" INTEGER PRIMARY KEY`) {
		t.Errorf("primary key should be rendered:\n%s", got)
	}
	if !strings.Contains(got, `"name" VARCHAR(50)`) {
		t.Errorf("draft type should appear in rebuild:\n%s", got)
	}
	// The stored default is "'anon'" (with its own quotes); designerLiteral
	// doubles every single quote, yielding DEFAULT '''anon'''.
	if !strings.Contains(got, `DEFAULT '''anon'''`) {
		t.Errorf("nullable default should be rendered as quoted literal:\n%s", got)
	}
	if strings.Contains(got, "ALTER COLUMN") {
		t.Errorf("SQLite must not emit ALTER COLUMN:\n%s", got)
	}
}

func TestDesignerDDLMySQLModify(t *testing.T) {
	orig := basicColumns()
	draft := draftFromColumns(orig)
	draft[1].Type = "VARCHAR(255)"
	got, err := designerDDL("app", "users", orig, draft, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "ALTER TABLE `app`.`users` MODIFY COLUMN `name` VARCHAR(255)") {
		t.Fatalf("missing MODIFY COLUMN:\n%s", got)
	}
	if strings.Contains(got, "ALTER COLUMN") {
		t.Errorf("MySQL should not use ALTER COLUMN:\n%s", got)
	}
}

func TestDesignerDiffColumns(t *testing.T) {
	orig := []dbcore.ColumnInfo{
		{Name: "ID", Type: "INTEGER"},
		{Name: "Name", Type: "TEXT", Nullable: true},
		{Name: "gone", Type: "TEXT"},
	}
	draft := []colDraft{
		{Name: "id", Type: "BIGINT"},
		{Name: "Name", Type: "TEXT", Nullable: true},
		{Name: "fresh", Type: "TEXT"},
	}
	added, changed, removed := diffColumns(orig, draft)
	if len(added) != 1 || added[0] != "fresh" {
		t.Errorf("added = %v", added)
	}
	if len(changed) != 1 || changed[0] != "id" {
		t.Errorf("changed = %v", changed)
	}
	if len(removed) != 1 || removed[0] != "gone" {
		t.Errorf("removed = %v", removed)
	}
}
