package main

// enumsrc.go — the source of a user-defined enum type.
//
// The kernel reports an enum type as its name and its labels in declaration
// order; that is the whole definition, so the CREATE statement can be
// composed from it. The engine's own spelling of the type is used where it
// has one (PostgreSQL), and an engine without the concept never reaches
// here: its tree shows no enum types at all.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// enumTypeDDL renders the CREATE statement of one enum type.
//
// The labels are quoted as string literals, the way the engine stores them:
// a label with an apostrophe in it is doubled, not dropped.
func enumTypeDDL(schema string, e dbcore.EnumTypeInfo) string {
	if len(e.Labels) == 0 {
		return fmt.Sprintf("-- %s: 该类型没有标签", e.Name)
	}
	labels := make([]string, len(e.Labels))
	for i, label := range e.Labels {
		labels[i] = "'" + strings.ReplaceAll(label, "'", "''") + "'"
	}
	name := e.Name
	if strings.TrimSpace(schema) != "" {
		name = dbcore.QuoteDoubleIdent(schema) + "." + dbcore.QuoteDoubleIdent(e.Name)
	} else {
		name = dbcore.QuoteDoubleIdent(e.Name)
	}
	return fmt.Sprintf("CREATE TYPE %s AS ENUM (\n  %s\n);", name, strings.Join(labels, ",\n  "))
}

// enumTypeLabels renders the labels on one line, for a compact view beside
// the type's name.
func enumTypeLabels(e dbcore.EnumTypeInfo) string {
	return strings.Join(e.Labels, ", ")
}
