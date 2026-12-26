package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// filebudget_test.go — a line budget for the source files of this package and
// of the plugin module, so the app.go split is done once and not redone.
//
// Status: active gate. Stage: added 2026-12-26 with the app.go split
// (docs/evolution-plan-2.md C1).
//
// app.go was 6,795 lines when it was cut into sixteen files; without a gate
// the next feature lands back in whatever file happens to be open and the
// same drift starts again. The rules, read from the working tree every run:
//
//   - every non-test .go file stays at or under defaultMaxLines;
//   - a file listed in legacyMax may exceed that, but only up to its recorded
//     ceiling — the table is a ratchet, not a licence. Once a file is more
//     than tightenSlack lines BELOW its ceiling, the test asks for the table
//     to be lowered, so an old number cannot keep justifying a size nobody
//     needs.
//
// i18n*.go are excluded: they are translation tables, and every new UI string
// is supposed to add a line there. New files are never added to legacyMax;
// a file that outgrows the budget is split the way app.go was — move the
// declarations verbatim and prove it by keeping `go test -list` identical.
const (
	defaultMaxLines = 1200
	tightenSlack    = 60
)

// legacyMax records, per file, the line count it had when this gate was
// added. Lower an entry when the file shrinks; never raise one.
var legacyMax = map[string]int{
	"db.go":                      2457,
	"page.go":                    1855,
	"tree.go":                    1256,
	"cmd/viva-sqlplugin/main.go": 1254,
}

// lineBudgetViolations applies the budget to every non-test .go file directly
// in each of subdirs under root. Files are keyed root-relative (matching
// legacyMax), so the same function works on the module root and on a scratch
// directory. It reports checked files even when there is nothing to flag, so
// a caller can tell "clean" from "scanned nothing".
func lineBudgetViolations(root string, subdirs []string) (violations []string, checked int, err error) {
	for _, sub := range subdirs {
		dir := filepath.Join(root, sub)
		ents, err := os.ReadDir(dir)
		if err != nil {
			return nil, checked, err
		}
		for _, e := range ents {
			n := e.Name()
			if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || strings.HasPrefix(n, "i18n") {
				continue
			}
			rel := filepath.ToSlash(filepath.Join(sub, n))
			data, err := os.ReadFile(filepath.Join(dir, n))
			if err != nil {
				return nil, checked, err
			}
			lines := strings.Count(string(data), "\n")
			checked++
			ceil, legacy := legacyMax[rel]
			switch {
			case legacy && lines > ceil:
				violations = append(violations, fmt.Sprintf("%s is %d lines, above its legacy ceiling of %d: split it rather than raising the table", rel, lines, ceil))
			case legacy && lines < ceil-tightenSlack:
				violations = append(violations, fmt.Sprintf("%s is down to %d lines but legacyMax still says %d: lower the ceiling (ratchet %d)", rel, lines, ceil, tightenSlack))
			case !legacy && lines > defaultMaxLines:
				violations = append(violations, fmt.Sprintf("%s is %d lines, over the budget of %d: split it (move declarations verbatim, keep the test list identical) instead of adding it to legacyMax", rel, lines, defaultMaxLines))
			}
		}
	}
	return violations, checked, nil
}

func TestSourceFileLineBudget(t *testing.T) {
	violations, checked, err := lineBudgetViolations(".", []string{"", filepath.Join("cmd", "viva-sqlplugin")})
	if err != nil {
		t.Fatal(err)
	}
	// A clean result over three files would be a false green: the test only
	// means something when it actually saw the package.
	if checked < 100 {
		t.Fatalf("only %d source files found; is the test running from the module root?", checked)
	}
	for _, v := range violations {
		t.Error(v)
	}
	t.Logf("line budget: %d files checked, budget %d, %d legacy ceilings", checked, defaultMaxLines, len(legacyMax))
}

// TestLineBudgetGateBites proves the gate can fail: an oversized file and a
// stale ceiling in a scratch directory must each be reported, and the small
// files next to them must not. A budget that never fires is decoration.
func TestLineBudgetGateBites(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, lines int) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat("// x\n", lines)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("small.go", 40)
	write("i18n_extra.go", 5000) // translation tables are exempt
	write("big_test.go", 5000)   // tests are exempt
	write("db.go", 3000)         // legacy entry: 2457 is the ceiling
	scratch := filepath.Join(dir, "scratch.go")
	if err := os.WriteFile(scratch, []byte(strings.Repeat("// x\n", defaultMaxLines+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	violations, checked, err := lineBudgetViolations(dir, []string{""})
	if err != nil {
		t.Fatal(err)
	}
	if checked != 3 {
		t.Fatalf("checked %d files, want 3 (small.go, db.go, scratch.go); exemptions leaked or files were missed: %v", checked, violations)
	}
	joined := strings.Join(violations, "\n")
	for _, want := range []string{"scratch.go is", "db.go is 3000 lines, above its legacy ceiling of 2457"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no violation mentioning %q; got:\n%s", want, joined)
		}
	}
	for _, not := range []string{"small.go", "i18n_extra.go", "big_test.go"} {
		if strings.Contains(joined, not) {
			t.Errorf("exempt file %s was flagged:\n%s", not, joined)
		}
	}
	// And the ratchet direction: a legacy file far below its ceiling must be
	// asked to lower it.
	if err := os.Remove(scratch); err != nil {
		t.Fatal(err)
	}
	write("db.go", 2000)
	violations, _, err = lineBudgetViolations(dir, []string{""})
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) != 1 || !strings.Contains(violations[0], "lower the ceiling") {
		t.Errorf("stale ceiling not reported; got %v", violations)
	}
}
