package main

// checkfk.go — the CHECK-constraint editor's DDL.
//
// A CHECK constraint says what a row may hold ("age > 0"). The engines
// agree on the shape — ALTER TABLE ... ADD CONSTRAINT ... CHECK (...) — and
// differ on the removal: MySQL dropped the constraint with DROP CHECK (and
// only from 8.0.16), the others with DROP CONSTRAINT. SQLite keeps its
// CHECK clauses inside the table's definition and has no constraint
// catalog, so it cannot be changed without a rebuild.
//
// The statements are generated here without touching a database, so the UI
// can show exactly what would be sent.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// checkDraft is an editable CHECK constraint: its name and its expression.
type checkDraft struct {
	Name       string
	Expression string
}

// checkSupported reports whether the engine can list and change CHECK
// constraints at all. SQLite cannot: its CHECK clauses live inside the
// table definition and there is no constraint catalog.
func checkSupported(dialect string) bool {
	engine := kernelKind(dialect)
	if engine == string(dbcore.KindSQLite) || engine == "" {
		return false
	}
	// The engines that report CHECK constraints in a catalog. DM8's Oracle-
	// compatible ALL_CONSTRAINTS was verified on a live 20241022 instance;
	// the plugin reads it because the kernel driver has no ExtraMetadataReader.
	switch engine {
	case string(dbcore.KindPostgres), string(dbcore.KindMySQL),
		string(dbcore.KindMSSQL), string(dbcore.KindOracle), string(dbcore.KindDM):
		return true
	}
	return false
}

// createCheckDDL builds the statement that adds one CHECK constraint.
//
// The expression is written as the user typed it: it is SQL, and the engine
// is the one that says whether it makes sense. Only the constraint's name is
// quoted — an expression's own identifiers belong to the engine's dialect.
func createCheckDDL(schema, table string, d checkDraft, dialect string) (string, error) {
	if !checkSupported(dialect) {
		return "", fmt.Errorf("%s 不支持 CHECK 约束", engineLabel(dialect))
	}
	name := strings.TrimSpace(d.Name)
	if name == "" {
		return "", fmt.Errorf("约束名为空")
	}
	expr := strings.TrimSpace(d.Expression)
	if expr == "" {
		return "", fmt.Errorf("约束 %q 没有表达式", name)
	}
	return fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s CHECK (%s);",
		designerTableName(schema, table, dialect), designerIdent(name, dialect), expr), nil
}

// dropCheckDDL builds the statement that drops one CHECK constraint.
//
// MySQL spells the removal DROP CHECK (8.0.16 and later); the other
// engines use DROP CONSTRAINT.
func dropCheckDDL(schema, table, name, dialect string) string {
	if strings.TrimSpace(name) == "" {
		return ""
	}
	kind := kernelKind(dialect)
	qtable := designerTableName(schema, table, dialect)
	if kind == string(dbcore.KindMySQL) {
		return fmt.Sprintf("ALTER TABLE %s DROP CHECK %s;", qtable, designerIdent(name, dialect))
	}
	return fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT %s;", qtable, designerIdent(name, dialect))
}

// checkLabel names a constraint for the list: its name, then the expression
// it enforces.
func checkLabel(c dbcore.CheckConstraintInfo) string {
	if c.Expression == "" {
		return c.Name
	}
	return c.Name + " " + c.Expression
}
