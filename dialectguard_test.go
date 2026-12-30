package main

// dialectguard_test.go — mechanical enforcement of the architecture boundary:
// common-layer files must not branch on the engine kind to generate or execute
// operational SQL. That logic belongs in a dialect-owner module (ident.go,
// sqlexport.go, syncdb.go, designer.go, ...) so the common layer stays
// engine-blind and the rule is checked by CI instead of by review.
//
// The upstream `viva vet` accepts only its own fixed checks and cannot be
// extended with project rules (viva-local is an upstream mirror), so the gate
// runs as an AST test in `go test` — the same CI command that runs viva vet.
// Adding `if kernelKind(...) == "mysql" { return "SELECT ..." }` to page.go
// or app.go turns TestDialectBoundaryInCommonLayer red.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// dialectOwnerFiles are the modules allowed to branch on the engine kind while
// producing SQL or engine-specific behaviour. Each owns one dialect concern.
var dialectOwnerFiles = map[string]bool{
	"ident.go":          true,  // identifier quoting
	"sqlexport.go":      true,  // literal/blob escaping + MySQL session probe
	"syncdb.go":         true,  // cross-engine table/row copy DDL
	"designer.go":       true,  // table designer DDL
	"createtable.go":    true,  // CREATE TABLE generation
	"ddlgen.go":         true,  // object DDL generation
	"comment.go":        true,  // comment statements
	"checkfk.go":        true,  // CHECK constraint statements
	"indexfk.go":        true,  // index / foreign key statements
	"grants.go":         true,  // privilege statements
	"sessions.go":       true,  // session list / kill recipes
	"locks.go":          true,  // lock monitor queries
	"databases.go":      true,  // database list queries
	"isolation.go":      true,  // SET TRANSACTION ISOLATION statements
	"maintenance.go":    true,  // VACUUM/ANALYZE/... statements
	"partition_ui.go":   true,  // partition browsing DDL/queries
	"renametable.go":    true,  // rename table statements
	"engines.go":        true,  // kernelKind definition itself
	"capabilities.go":   true,  // capability table + normalizeKind definition
	"sessionscope.go":   true,  // per-engine transaction state probes
	"transfer_ui.go":    true,  // transfer wizard (no SQL today; owned here)
	"multiexport.go":    true,  // multi-table export (dialect rides views)
	"sqlmultiselect.go": true,  // multi-select SQL generation
	"buildinfo.go":      true,  // engine labels
	"plugincatalog.go":  true,  // engine manifest parsing
	"plugindl.go":       true,  // plugin downloads per engine
	"monitor.go":        true,  // server-variable metric recipes per engine
	"planoracle.go":     true,  // Oracle text-plan parsing
	"app.go":            false, // the common layer: checked
	"page.go":           false,
	"db.go":             false,
	"tree.go":           false,
	"layout.go":         false,
	"diagnostics.go":    false,
	"exportqueue.go":    false,
	"exportfmt.go":      false,
	"exportcolumns.go":  false,
	"importfmt.go":      false,
	"gridbind.go":       false,
	"gridpaste.go":      false,
	"joinhint.go":       false,
	"vqb.go":            false,
	"vqbparse.go":       false,
	"vqbcanvas.go":      false,
	"ai_ui.go":          false,
	"ai.go":             false,
	"aioptimize.go":     false,
	"aicommand.go":      false,
	"aiprivacy.go":      false,
	"store.go":          false,
	"metacache.go":      false,
	"history.go":        false,
}

// dialectKindStrings are literal engine spellings a branch might compare to.
var dialectKindStrings = map[string]bool{
	"postgres": true, "postgresql": true, "mysql": true, "mariadb": true,
	"mssql": true, "sqlserver": true, "oracle": true, "dm": true, "dm8": true,
	"clickhouse": true, "trino": true, "sqlite": true, "redis": true,
	"duckdb": true, "mongodb": true, "mongo": true,
}

// sqlVerbRe matches a string literal that begins with an SQL statement keyword.
var sqlVerbRe = regexp.MustCompile(`^\s*(SELECT|INSERT|UPDATE|DELETE|CREATE|ALTER|DROP|PRAGMA|SHOW|EXPLAIN|BEGIN|COMMIT|ROLLBACK|WITH|SET|EXEC|TRUNCATE|VACUUM|ANALYZE|GRANT|REVOKE)\b`)

// sqlBuilderCalls are helper functions that produce or execute SQL. A dialect
// branch that calls one of them is generating operational SQL outside a
// dialect-owner module.
var sqlBuilderCalls = map[string]bool{
	"sqlIdent": true, "sqlTable": true, "sqlStringLiteral": true,
	"execOne": true, "execOneArgs": true, "execParams": true,
	"runScript": true, "runScriptViews": true,
	"batchUpdateStmt": true, "updateCellStmt": true,
	"insertRowStmt": true, "deleteRowStmt": true,
	"setCommentDDL": true, "createTableDDL": true,
	"indexDDL": true, "foreignKeyDDL": true, "checkDDL": true,
	"grantDDL": true, "renameTableDDL": true,
	"isolationSetSQL": true, "maintenanceSQL": true,
	"sessionListSQL": true, "sessionKillSQL": true,
	"lockListSQL": true, "databaseListSQL": true,
	"searchSQL": true,
}

// dialectViolation is one branch in a common-layer file.
type dialectViolation struct {
	Pos  string
	What string
}

// dialectGuardSource parses one Go source file and reports branches whose
// condition tests the engine kind and whose body produces or executes SQL.
// The source is standalone (no type info), so the match is syntactic: the
// condition must call kernelKind/normalizeKind or compare a `.Kind` selector
// against an engine spelling; the body must contain an SQL-verb literal or a
// call to a known SQL builder/executor.
func dialectGuardSource(filename, src string) ([]dialectViolation, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, err
	}
	var out []dialectViolation
	report := func(node ast.Node, what string) {
		p := fset.Position(node.Pos())
		out = append(out, dialectViolation{Pos: fmt.Sprintf("%s:%d", filename, p.Line), What: what})
	}
	checkBody := func(cond ast.Expr, body []ast.Stmt, node ast.Node) {
		if cond == nil || !exprTestsDialect(cond) {
			return
		}
		for _, st := range body {
			if stmtGeneratesSQL(st) {
				report(node, "dialect branch generates SQL in a common-layer file")
				return
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IfStmt:
			body := x.Body.List
			if x.Else != nil {
				body = append(append([]ast.Stmt{}, body...), x.Else)
			}
			checkBody(x.Cond, body, x)
		case *ast.SwitchStmt:
			body := []ast.Stmt{x.Body}
			checkBody(x.Tag, body, x)
		case *ast.CaseClause:
			// A switch on a dialect expression whose case body generates SQL:
			// the SwitchStmt check above catches it via the body walk, but a
			// case clause inside an expression switch is worth naming too.
			for _, e := range x.List {
				if exprTestsDialect(e) && stmtsGenerateSQL(x.Body) {
					report(x, "dialect case generates SQL in a common-layer file")
					break
				}
			}
		}
		return true
	})
	return out, nil
}

// exprTestsDialect reports whether an expression tests the engine kind: a
// call to kernelKind/normalizeKind/dbcoreKind, a `.Kind` selector compared to
// a literal or engine spelling, or a switch tag that is such a call.
func exprTestsDialect(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok {
				switch id.Name {
				case "kernelKind", "normalizeKind", "dbcoreKind", "engineSupports", "capabilitiesFor", "isBuiltInKind":
					found = true
				}
			}
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ {
				if kindSel(x.X) && engineLiteral(x.Y) || kindSel(x.Y) && engineLiteral(x.X) {
					found = true
				}
			}
		}
		return true
	})
	return found
}

// kindSel matches `x.Kind` / `x.Profile.Kind`.
func kindSel(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Kind"
}

// engineLiteral matches a string literal naming an engine, the built-in kind
// constants, or a call to engineLabel/engineEnvKey (which take the engine kind).
func engineLiteral(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return false
		}
		s := strings.Trim(x.Value, `"`+"`")
		return dialectKindStrings[s]
	case *ast.Ident:
		return x.Name == "builtInKind" || x.Name == "builtInKVKind"
	case *ast.CallExpr:
		if id, ok := x.Fun.(*ast.Ident); ok {
			switch id.Name {
			case "isBuiltInKind", "engineLabel", "engineEnvKey", "kernelKind", "normalizeKind":
				return true
			}
		}
	}
	return false
}

func stmtGeneratesSQL(st ast.Stmt) bool {
	if st == nil {
		return false
	}
	return nodeGeneratesSQL(st)
}

func stmtsGenerateSQL(sts []ast.Stmt) bool {
	for _, st := range sts {
		if stmtGeneratesSQL(st) {
			return true
		}
	}
	return false
}

// nodeGeneratesSQL walks a branch body looking for an SQL-verb literal or a
// call to a known SQL builder/executor.
func nodeGeneratesSQL(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(x ast.Node) bool {
		if found {
			return false
		}
		switch y := x.(type) {
		case *ast.BasicLit:
			if y.Kind == token.STRING {
				s := strings.Trim(y.Value, `"`+"`")
				if sqlVerbRe.MatchString(s) {
					found = true
				}
			}
		case *ast.CallExpr:
			if id, ok := y.Fun.(*ast.Ident); ok && sqlBuilderCalls[id.Name] {
				found = true
			}
			if sel, ok := y.Fun.(*ast.SelectorExpr); ok && sqlBuilderCalls[sel.Sel.Name] {
				found = true
			}
		}
		return true
	})
	return found
}

// TestDialectBoundaryInCommonLayer is the gate: every root non-test Go file
// that is not a dialect owner is scanned, and any dialect branch that builds
// or executes SQL fails the build.
// rootCommonLayerFiles lists the root module's non-test Go files that are NOT
// dialect owners: the files both architecture gates scan. The allowlist is
// fail-safe: a brand-new file is scanned unless it explicitly becomes an owner.
func rootCommonLayerFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	var files []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if dialectOwnerFiles[name] {
			continue
		}
		files = append(files, name)
	}
	sort.Strings(files)
	return files
}

func TestDialectBoundaryInCommonLayer(t *testing.T) {
	var all []dialectViolation
	for _, name := range rootCommonLayerFiles(t) {
		data, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		v, err := dialectGuardSource(name, string(data))
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		all = append(all, v...)
	}
	if len(all) > 0 {
		var b strings.Builder
		b.WriteString("dialect branches generating SQL in common-layer files (move the SQL into a dialect-owner module):\n")
		for _, v := range all {
			fmt.Fprintf(&b, "  %s: %s\n", v.Pos, v.What)
		}
		t.Fatal(b.String())
	}
}

// TestDialectGuardCatchesViolations proves the gate itself: a synthetic
// common-layer function with a dialect branch returning SQL is flagged, while
// the allowed shapes (a dialect branch that only shows a toast, or one that
// calls a parser rather than executing SQL) are not.
func TestDialectGuardCatchesViolations(t *testing.T) {
	bad := `package main
func f(p connProfile) string {
	if kernelKind(p.Kind) == "mysql" {
		return "SELECT @@sql_mode"
	}
	return ""
}
`
	v, err := dialectGuardSource("synthetic.go", bad)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) == 0 {
		t.Fatal("a dialect branch returning SQL was not flagged")
	}

	// A switch on normalizeKind whose case executes SQL is also flagged.
	badSwitch := `package main
func g(c *dbConn) {
	switch normalizeKind(c.Profile.Kind) {
	case "oracle":
		c.execOne(nil, "SELECT 1 FROM dual")
	}
}
`
	v, err = dialectGuardSource("synthetic.go", badSwitch)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) == 0 {
		t.Fatal("a dialect switch executing SQL was not flagged")
	}

	// Allowed: a dialect branch that only shows a warning (no SQL).
	okToast := `package main
func h(m *model, kind string) string {
	if normalizeKind(kind) == "oracle" {
		return "此引擎 DDL 隐式提交"
	}
	return ""
}
`
	v, err = dialectGuardSource("synthetic.go", okToast)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 0 {
		t.Fatalf("a non-SQL dialect branch was flagged: %+v", v)
	}

	// Allowed: a dialect branch that parses a result (no SQL generated).
	okParse := `package main
func k(root *planNode, raw string, kind string) {
	if kernelKind(kind) == "oracle" {
		parseOraclePlan(raw)
	}
}
`
	v, err = dialectGuardSource("synthetic.go", okParse)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 0 {
		t.Fatalf("a non-SQL dialect branch was flagged: %+v", v)
	}
}
