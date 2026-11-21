package main

// params.go — named-parameter support for the SQL editor. DBeaver's `:name`
// style: the editor scans a statement for named parameters, prompts for their
// values in a dialog, and executes with the values BOUND (never spliced into
// the SQL text), so a value can never inject SQL.
//
// Only `:name` tokens participate. `@var`, `$var`, `?` and PostgreSQL's `::`
// casts stay verbatim: mixing them with bound parameters would break argument
// order, so the supported form is documented in the prompt dialog.

import (
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// paramRow is one dialog row: the parameter's name and the value being bound.
type paramRow struct {
	Name  string
	Value string
}

// isColonParam reports whether the variable token at t is a bindable `:name`:
// it must start with ':' (not @ $ ?) and must not be a PostgreSQL cast —
// the tokenizer merges adjacent variable tokens, so `x::int` arrives as one
// "::int" token; the preceding-char check covers any split shape.
func isColonParam(sql string, t sqlToken) bool {
	if t.Kind != tokVariable || t.End-t.Start < 2 || sql[t.Start] != ':' {
		return false
	}
	if strings.HasPrefix(sql[t.Start:t.End], "::") || (t.Start > 0 && sql[t.Start-1] == ':') {
		return false
	}
	return true
}

// sqlParamNames returns the distinct `:name` parameters of a script in order
// of first appearance. Strings, quoted identifiers and comments never yield
// parameters (the tokenizer protects them), and the bare `:` of a PostgreSQL
// cast (`x::int`) is not a parameter.
func sqlParamNames(sql string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range tokenizeSQL(sql) {
		if !isColonParam(sql, t) {
			continue
		}
		name := sql[t.Start+1 : t.End]
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// rewriteSQLParams replaces every `:name` token with a positional `?` and
// returns the bound values in appearance order — the exact shape the kernel's
// Execute/ExecuteIn accept. Repeated names bind the same value each time.
// Values bind as text: the value the user typed is text semantics, and the
// engine's own affinity/cast rules apply (DBeaver binds the same way).
func rewriteSQLParams(sql string, values map[string]string) (string, []dbcore.Value) {
	var args []dbcore.Value
	var b strings.Builder
	last := 0
	for _, t := range tokenizeSQL(sql) {
		if !isColonParam(sql, t) {
			continue
		}
		b.WriteString(sql[last:t.Start])
		b.WriteByte('?')
		args = append(args, dbcore.Value{Kind: dbcore.ValText, S: values[sql[t.Start+1:t.End]]})
		last = t.End
	}
	b.WriteString(sql[last:])
	return b.String(), args
}

// encodeParamValues packs dialog rows into the comparable string the effect
// key carries: name\x00value joined with \x01, order preserved.
func encodeParamValues(rows []paramRow) string {
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		parts = append(parts, r.Name+"\x00"+r.Value)
	}
	return strings.Join(parts, "\x01")
}

// decodeParamValues unpacks the effect key's parameter payload.
func decodeParamValues(packed string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(packed, "\x01") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "\x00")
		out[name] = value
	}
	return out
}
