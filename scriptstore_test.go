package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setScriptTestProfile points script storage at an isolated temp profile,
// mirroring the override pattern used by metacache_test.go.
func setScriptTestProfile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	return dir
}

func TestScriptSaveLoad(t *testing.T) {
	setScriptTestProfile(t)

	if err := saveScript("report", "select 1;"); err != nil {
		t.Fatalf("saveScript: %v", err)
	}
	got, err := loadScript("report")
	if err != nil {
		t.Fatalf("loadScript: %v", err)
	}
	if got != "select 1;" {
		t.Fatalf("loadScript = %q, want %q", got, "select 1;")
	}

	// Saving the same name again must replace the content (atomicWrite path).
	if err := saveScript("report", "select 2;"); err != nil {
		t.Fatalf("re-save: %v", err)
	}
	got, err = loadScript("report")
	if err != nil || got != "select 2;" {
		t.Fatalf("after re-save = %q, %v", got, err)
	}

	if _, err := loadScript("missing"); !os.IsNotExist(err) {
		t.Fatalf("loadScript(missing) error = %v, want not-exist", err)
	}
}

func TestScriptList(t *testing.T) {
	dir := setScriptTestProfile(t)

	// Fresh profile: list is empty (and scriptsDir gets created).
	if got := listScripts(); len(got) != 0 {
		t.Fatalf("fresh list = %+v, want empty", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "scripts")); err != nil {
		t.Fatalf("scripts dir not created: %v", err)
	}

	if err := saveScript("zeta", "Z"); err != nil {
		t.Fatal(err)
	}
	if err := saveScript("alpha", "A"); err != nil {
		t.Fatal(err)
	}
	if err := saveScript("beta", "B"); err != nil {
		t.Fatal(err)
	}
	// A non-.sql file in the directory must be ignored.
	if err := os.WriteFile(filepath.Join(dir, "scripts", "ignore.txt"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := listScripts()
	if len(got) != 3 {
		t.Fatalf("list len = %d, want 3: %+v", len(got), got)
	}
	wantNames := []string{"alpha", "beta", "zeta"}
	wantText := []string{"A", "B", "Z"}
	for i, s := range got {
		if s.Name != wantNames[i] || s.Text != wantText[i] {
			t.Fatalf("list[%d] = %+v, want name=%q text=%q", i, s, wantNames[i], wantText[i])
		}
		if s.Modified.IsZero() {
			t.Fatalf("list[%d] has zero Modified: %+v", i, s)
		}
	}
}

func TestScriptDelete(t *testing.T) {
	setScriptTestProfile(t)

	if err := saveScript("gone", "delete me"); err != nil {
		t.Fatal(err)
	}
	if err := deleteScript("gone"); err != nil {
		t.Fatalf("deleteScript: %v", err)
	}
	if _, err := loadScript("gone"); !os.IsNotExist(err) {
		t.Fatalf("deleted script still loadable: %v", err)
	}
	// Deleting a missing script is a no-op, not an error.
	if err := deleteScript("gone"); err != nil {
		t.Fatalf("deleteScript(missing) = %v, want nil", err)
	}
}

func TestScriptRename(t *testing.T) {
	setScriptTestProfile(t)

	if err := saveScript("old", "rename me"); err != nil {
		t.Fatal(err)
	}
	if err := renameScript("old", "new"); err != nil {
		t.Fatalf("renameScript: %v", err)
	}
	if _, err := loadScript("old"); !os.IsNotExist(err) {
		t.Fatalf("old name still present after rename: %v", err)
	}
	got, err := loadScript("new")
	if err != nil || got != "rename me" {
		t.Fatalf("renamed content = %q, %v", got, err)
	}
	if names := scriptNames(listScripts()); len(names) != 1 || names[0] != "new" {
		t.Fatalf("list after rename = %v", names)
	}

	// Renaming to the same cleaned name is a no-op and preserves content.
	if err := renameScript("new", " new "); err != nil {
		t.Fatalf("same-name rename = %v", err)
	}
	got, err = loadScript("new")
	if err != nil || got != "rename me" {
		t.Fatalf("same-name rename lost content = %q, %v", got, err)
	}
	// Renaming a missing script reports the read error.
	if err := renameScript("nope", "other"); !os.IsNotExist(err) {
		t.Fatalf("renameScript(missing) = %v, want not-exist", err)
	}
}

func TestScriptNameSanitizing(t *testing.T) {
	dir := setScriptTestProfile(t)

	tests := []struct {
		input string
		want  string // expected cleaned name (without .sql)
	}{
		{"  spaced  ", "spaced"},
		{"", "untitled"},
		{"   ", "untitled"},
		{"..", ".."},                       // dots alone are a legal name segment, no separator
		{`..\..\evil`, "....evil"},         // separators removed -> stays inside scripts/
		{"../../evil", "....evil"},         // forward-slash traversal removed
		{"a\tb\nc", "abc"},                 // control characters removed
		{strings.Repeat("x", 130), strings.Repeat("x", maxScriptNameBytes)},
	}
	for _, tc := range tests {
		p, err := scriptPath(tc.input)
		if err != nil {
			t.Fatalf("scriptPath(%q): %v", tc.input, err)
		}
		want := filepath.Join(dir, "scripts", tc.want+".sql")
		if p != want {
			t.Fatalf("scriptPath(%q) = %q, want %q", tc.input, p, want)
		}
		// Every sanitized name must stay directly inside scripts/.
		if filepath.Dir(p) != filepath.Join(dir, "scripts") {
			t.Fatalf("scriptPath(%q) escaped scripts dir: %q", tc.input, p)
		}
	}

	// A traversal attempt must create nothing outside scripts/.
	if err := saveScript(`..\escape`, "payload"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.sql")); !os.IsNotExist(err) {
		t.Fatalf("file escaped scripts dir: %v", err)
	}
	got, err := loadScript(`..\escape`)
	if err != nil || got != "payload" {
		t.Fatalf("traversal-named script = %q, %v", got, err)
	}
}

func TestScriptEmptyName(t *testing.T) {
	dir := setScriptTestProfile(t)

	if err := saveScript("", "empty name text"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "scripts", "untitled.sql")
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("empty name did not map to untitled.sql: %v", err)
	}
	got, err := loadScript("")
	if err != nil || got != "empty name text" {
		t.Fatalf("loadScript(empty) = %q, %v", got, err)
	}
	if names := scriptNames(listScripts()); len(names) != 1 || names[0] != "untitled" {
		t.Fatalf("list after empty save = %v", names)
	}
	// A later empty save overwrites rather than duplicating.
	if err := saveScript("   ", "second"); err != nil {
		t.Fatal(err)
	}
	if scripts := listScripts(); len(scripts) != 1 || scripts[0].Text != "second" {
		t.Fatalf("empty-name overwrite = %+v", scripts)
	}
}

// scriptNames is a small test helper for the names in a listing.
func scriptNames(scripts []sqlScript) []string {
	names := make([]string, 0, len(scripts))
	for _, s := range scripts {
		names = append(names, s.Name)
	}
	return names
}
