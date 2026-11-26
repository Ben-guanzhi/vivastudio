package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestTranslationCoverage guards the i18n table: a Chinese string literal that
// is shown to the user but has no English entry is a coverage gap. This test
// scans the source files that own the UI chrome and reports unwrapped or
// untranslated literals. It intentionally focuses on files whose strings are
// user-visible; pure logic/protocol files are excluded.
func TestTranslationCoverage(t *testing.T) {
	files := []string{
		"layout.go", "page.go", "app.go",
		"designer_ui.go", "multiexport.go", "virtualfk_ui.go",
		"er_ui.go", "search_ui.go", "scripts_ui.go", "diff_ui.go",
		"plan_ui.go", "sqleditor.go", "params_ui.go", "prefs_ui.go",
		"sessions_ui.go", "transfer_ui.go", "kv_ui.go", "tree.go", "ddlgen.go", "findbar_ui.go", "monitor_ui.go",
		"isolation.go", "partition_ui.go", "buildinfo.go", "exportlimit.go", "gridpaste.go", "mockdata.go", "mock_ui.go", "grants_tab.go", "maintenance.go", "plan_cmp.go", "plan_diff.go", "vqb_ui.go", "ai.go", "ai_ui.go", "blob_ui.go", "blobhex.go", "create_table_ui.go", "erforce.go", "databases.go", "databases_ui.go", "plugincatalog.go", "plugindl.go", "plugindl_ui.go", "sslcert_test.go", "exportcolumns.go", "blobimage.go", "connectdiag.go", "vqbcanvas.go", "vqbcanvas_ui.go", "aiprovider.go", "exportqueue.go", "exporttasks_ui.go", "renametable.go", "renametable_ui.go", "driverparams.go", "driverparams_ui.go", "sqldiag.go", "semanticcomplete.go", "syncdb.go", "syncdb_ui.go",
	}
	// Match a Go double-quoted literal, then keep the ones with CJK.
	literal := regexp.MustCompile(`"([^"\\]*(?:\\.[^"\\]*)*)"`)
	cjk := regexp.MustCompile(`[\x{4e00}-\x{9fff}]`)
	// A format string's % verbs are kept by tr, so a translated key is the
	// literal itself; verify every CJK literal is either a dictionary key or
	// appears immediately after tr( (already wrapped, key still required).
	missing := map[string]bool{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, m := range literal.FindAllStringSubmatch(string(data), -1) {
			// Unquote so the key matches the runtime string (escapes like
			// backslashes must not be compared literally).
			decoded, err := strconv.Unquote(m[0])
			if err != nil {
				continue
			}
			s := decoded
			if !cjk.MatchString(s) {
				continue
			}
			// Skip comments and SQL/protocol-ish strings by checking the
			// dictionary is the authority: every CJK literal expected to be
			// visible must have an entry (source language entry is implicit).
			if _, ok := translations[s]; !ok {
				missing[s] = true
			}
		}
	}
	if len(missing) == 0 {
		return
	}
	// Report a bounded sample so a regression is actionable.
	var sample []string
	for s := range missing {
		if len(sample) < 25 {
			sample = append(sample, s)
		}
	}
	t.Errorf("%d CJK literals lack a translation entry; sample: %s",
		len(missing), strings.Join(sample, " | "))
}
