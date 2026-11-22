package main

// enumsrc_test.go — the enum type's source: the CREATE statement composed
// from the type's labels, and the labels' own escaping.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestEnumTypeDDL(t *testing.T) {
	e := dbcore.EnumTypeInfo{Name: "mood", Labels: []string{"sad", "ok", "happy"}}
	stmt := enumTypeDDL("app", e)
	if !strings.Contains(stmt, `CREATE TYPE "app"."mood" AS ENUM`) {
		t.Fatalf("stmt = %q", stmt)
	}
	// The labels keep their declaration order.
	if !strings.Contains(stmt, "'sad',\n  'ok',\n  'happy'") {
		t.Fatalf("stmt = %q", stmt)
	}
}

func TestEnumTypeDDLWithoutASchema(t *testing.T) {
	e := dbcore.EnumTypeInfo{Name: "mood", Labels: []string{"ok"}}
	stmt := enumTypeDDL("", e)
	if !strings.Contains(stmt, `CREATE TYPE "mood" AS ENUM`) {
		t.Fatalf("stmt = %q", stmt)
	}
}

func TestEnumTypeDDLEscapesTheLabels(t *testing.T) {
	e := dbcore.EnumTypeInfo{Name: "odd", Labels: []string{"it's", "plain"}}
	stmt := enumTypeDDL("app", e)
	if !strings.Contains(stmt, "'it''s'") {
		t.Fatalf("the label was not escaped: %q", stmt)
	}
}

func TestEnumTypeDDLWithNoLabels(t *testing.T) {
	// A type without labels has no CREATE statement to show; the comment
	// says so rather than writing a broken one.
	stmt := enumTypeDDL("app", dbcore.EnumTypeInfo{Name: "empty"})
	if !strings.HasPrefix(stmt, "-- ") {
		t.Fatalf("stmt = %q", stmt)
	}
	if strings.Contains(stmt, "CREATE TYPE") {
		t.Fatalf("a broken statement was produced: %q", stmt)
	}
}

func TestEnumTypeLabels(t *testing.T) {
	e := dbcore.EnumTypeInfo{Name: "mood", Labels: []string{"sad", "ok"}}
	if got := enumTypeLabels(e); got != "sad, ok" {
		t.Fatalf("labels = %q", got)
	}
}
