package main

// mysql_comment_test.go — MySQL's one-line comment statements, verified on a
// live 8.4 instance. The old client refused both, claiming they needed a
// table rebuild; the ALTERs do not.
//
// A column comment must reproduce the column's own type: a MODIFY that
// changes the type silently would be worse than refusing to set a comment,
// so a missing type is an error, not a guess.

import "testing"

func TestMySQLTableCommentDDL(t *testing.T) {
	target := commentTarget{Kind: "table", Schema: "dbcore", Name: "users"}
	stmt, err := setCommentDDL(target, "a table note", "mysql")
	if err != nil {
		t.Fatalf("table comment: %v", err)
	}
	if stmt != `ALTER TABLE "dbcore"."users" COMMENT = 'a table note';` {
		t.Fatalf("stmt = %q", stmt)
	}
	// Clearing is the same statement with an empty literal.
	cleared, err := clearCommentDDL(target, "mysql")
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	if cleared != `ALTER TABLE "dbcore"."users" COMMENT = '';` {
		t.Fatalf("cleared = %q", cleared)
	}
}

func TestMySQLColumnCommentDDL(t *testing.T) {
	target := commentTarget{
		Kind: "column", Schema: "dbcore", Name: "users",
		Column: "name", ColumnType: "VARCHAR(64)",
	}
	stmt, err := setCommentDDL(target, "a column note", "mysql")
	if err != nil {
		t.Fatalf("column comment: %v", err)
	}
	want := `ALTER TABLE "dbcore"."users" MODIFY COLUMN "name" VARCHAR(64) COMMENT 'a column note';`
	if stmt != want {
		t.Fatalf("stmt = %q, want %q", stmt, want)
	}
}

func TestMySQLColumnCommentRefusesWithoutType(t *testing.T) {
	target := commentTarget{
		Kind: "column", Schema: "dbcore", Name: "users", Column: "name",
	}
	if _, err := setCommentDDL(target, "note", "mysql"); err == nil {
		t.Fatal("a column comment without the column's type was accepted")
	}
}

func TestMySQLCommentEscapesQuotes(t *testing.T) {
	target := commentTarget{Kind: "table", Name: "t"}
	stmt, err := setCommentDDL(target, "it's fine", "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if stmt != `ALTER TABLE "t" COMMENT = 'it''s fine';` {
		t.Fatalf("stmt = %q", stmt)
	}
}
