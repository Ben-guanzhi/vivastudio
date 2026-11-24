package main

// atomicwrite_test.go -?the config-not-saved bug: Windows os.Rename refuses
// to replace an existing file, and the ignored error silently lost every
// profile after the first connection.json was created.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicWriteReplacesExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "connections.json")

	// First write: create.
	if err := atomicWrite(path, []byte(`[]`)); err != nil {
		t.Fatalf("first write: %v", err)
	}
	// Second write: replace the existing file -?this is where os.Rename
	// alone fails on Windows.
	if err := atomicWrite(path, []byte(`[{"name":"mysql"}]`)); err != nil {
		t.Fatalf("replace write: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `[{"name":"mysql"}]` {
		t.Fatalf("content was not replaced: %q", data)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("tmp file left behind: %v", err)
	}
}

func TestSaveProfilesReplacesExisting(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	// First save.
	saveProfiles([]connProfile{{Name: "a", Kind: builtInKind}}, nil, nil, nil)
	// Second save must replace, not silently fail.
	warned := saveProfiles([]connProfile{{Name: "b", Kind: "mysql", Host: "h"}}, nil, nil, nil)
	if len(warned) != 0 {
		t.Fatalf("unexpected warnings: %v", warned)
	}
	got := loadProfiles()
	if len(got) != 1 || got[0].Name != "b" || got[0].Kind != "mysql" {
		t.Fatalf("second save did not replace: %+v", got)
	}
}
