package main

// mysql_comment_test.go — MySQL's one-line comment statements, verified on a
// live 8.4 instance. The old client refused both, claiming they needed a
// table rebuild; the ALTERs do not.
//
// A column comment must reproduce the column's own type: a MODIFY that
// changes the type silently would be worse than refusing to set a comment,
// so a missing type is an error, not a guess.

import (
	"strings"
	"testing"
)

func TestMySQLTableCommentDDL(t *testing.T) {
	target := commentTarget{Kind: "table", Schema: "dbcore", Name: "users"}
	stmt, err := setCommentDDL(target, "a table note", "mysql")
	if err != nil {
		t.Fatalf("table comment: %v", err)
	}
	// Backticks, not ANSI double quotes: these statements are EXECUTED, and a
	// live MySQL 8.4 reads "name" as a string literal unless ANSI_QUOTES is set
	// (this app never sets it). The previous double-quoted shape died with
	// ERROR 1064, so a table comment could never be set on a MySQL connection.
	// This assertion used to pin that broken shape; it now pins the form the
	// server accepts.
	if stmt != "ALTER TABLE `dbcore`.`users` COMMENT = 'a table note';" {
		t.Fatalf("stmt = %q", stmt)
	}
	// Clearing is the same statement with an empty literal.
	cleared, err := clearCommentDDL(target, "mysql")
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	if cleared != "ALTER TABLE `dbcore`.`users` COMMENT = '';" {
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
	want := "ALTER TABLE `dbcore`.`users` MODIFY COLUMN `name` VARCHAR(64) COMMENT 'a column note';"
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
	if stmt != "ALTER TABLE `t` COMMENT = 'it''s fine';" {
		t.Fatalf("stmt = %q", stmt)
	}
}

// TestMySQLCommentDoublesBackslash pins the metadata-corruption fix measured on a
// live 8.4: the comment "订单表: it's \ tricky" came back as "订单表: it's  tricky"
// because MySQL consumes \-space as an escape. The text the user typed must be the
// text the database holds.
func TestMySQLCommentDoublesBackslash(t *testing.T) {
	target := commentTarget{Kind: "table", Name: "t"}
	stmt, err := setCommentDDL(target, `a\b`, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if stmt != `ALTER TABLE `+"`t`"+` COMMENT = 'a\\b';` {
		t.Fatalf("stmt = %q", stmt)
	}
	// The engines that store a backslash literally must not double it: doubling
	// there would corrupt in the opposite direction.
	for _, d := range []string{"postgres", "oracle", "dm", "mssql"} {
		s, err := setCommentDDL(target, `a\b`, d)
		if err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		if strings.Contains(s, `a\\b`) {
			t.Fatalf("%s: backslash doubled where the server stores it literally: %s", d, s)
		}
	}
}
