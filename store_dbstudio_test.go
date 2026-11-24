package main

// store_dbstudio_test.go —the dbstudio patterns ported into vivastudio's
// store: (1) a corrupt config is archived and never silently overwritten,
// (2) an unwritable user-config dir falls back beside the executable.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCorruptConfigIsArchivedNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	oldOverride := profileDirOverride
	profileDirOverride = dir
	oldFailed := profilesLoadFailed
	profilesLoadFailed = false
	t.Cleanup(func() {
		profileDirOverride = oldOverride
		profilesLoadFailed = oldFailed
	})

	path := filepath.Join(dir, "connections.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	// load marks the file corrupt.
	got := loadProfiles()
	if len(got) != 0 {
		t.Fatalf("corrupt file yielded profiles: %+v", got)
	}
	if !profilesLoadFailed {
		t.Fatal("corrupt file did not set the protection flag")
	}

	// save must refuse and archive, NOT replace the original.
	warned := saveProfiles([]connProfile{{Name: "new", Kind: builtInKind}}, nil, nil, nil)
	if len(warned) == 0 || !strings.Contains(warned[0], "解析失败") {
		t.Fatalf("save did not refuse: %v", warned)
	}
	backup, err := os.ReadFile(path + ".corrupt")
	if err != nil || string(backup) != "{not json" {
		t.Fatalf("corrupt backup wrong: %q / %v", backup, err)
	}
	original, _ := os.ReadFile(path)
	if string(original) != "{not json" {
		t.Fatalf("original corrupt file was overwritten: %q", original)
	}
}

func TestWritableDirProbe(t *testing.T) {
	dir := t.TempDir()
	if !dirWritable(dir) {
		t.Fatal("a temp dir must be writable")
	}
	// A path under a file (not a directory) cannot be created.
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if dirWritable(filepath.Join(blocker, "child")) {
		t.Fatal("a path under a file must not be reported writable")
	}
}
