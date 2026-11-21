package main

// scriptstore.go — project/script management as pure file storage. SQL
// scripts live as individual *.sql files under <profileDir>/scripts. There is
// no index file to corrupt: the directory itself is the catalog, and every
// operation derives its path from the (sanitized) script name.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// sqlScript is one saved SQL script as reported by listScripts. Name is the
// script name WITHOUT the ".sql" suffix — the same name saveScript/loadScript
// accept — so a listed script can be fed straight back into the CRUD helpers.
type sqlScript struct {
	Name     string
	Text     string
	Modified time.Time
}

// scriptsDir is the directory holding the *.sql files. It is created on
// demand, so a fresh profile needs no setup before the first save.
func scriptsDir() (string, error) {
	base, err := profileDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "scripts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// cleanScriptName makes a user-supplied name safe to use as a single file
// name inside scriptsDir: directory separators and control characters are
// dropped, surrounding whitespace is trimmed, and an empty result becomes
// "untitled". Names are truncated to maxScriptNameBytes (UTF-8 safe).
func cleanScriptName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r == '\\' || r == '/' || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	if cleaned == "" {
		return "untitled"
	}
	// Trim by bytes without splitting a multi-byte rune.
	if len(cleaned) > maxScriptNameBytes {
		cut := 0
		for _, r := range cleaned {
			w := len(string(r))
			if cut+w > maxScriptNameBytes {
				break
			}
			cut += w
		}
		cleaned = cleaned[:cut]
	}
	return cleaned
}

// maxScriptNameBytes bounds the base name before the ".sql" suffix is added.
const maxScriptNameBytes = 120

// scriptPath returns the on-disk path for a script name. Every CRUD helper
// goes through here, so no caller can escape scriptsDir with "..", a Windows
// drive path or an embedded separator.
func scriptPath(name string) (string, error) {
	dir, err := scriptsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, cleanScriptName(name)+".sql"), nil
}

// saveScript writes text to the named script atomically (tmp + rename), so a
// crash or a Defender scan cannot leave a half-written script behind.
func saveScript(name, text string) error {
	path, err := scriptPath(name)
	if err != nil {
		return err
	}
	return atomicWrite(path, []byte(text))
}

// loadScript reads the named script's text.
func loadScript(name string) (string, error) {
	path, err := scriptPath(name)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// deleteScript removes the named script. A missing script is not an error.
func deleteScript(name string) error {
	path, err := scriptPath(name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// listScripts returns every *.sql file in scriptsDir, sorted by script name,
// with the file's modification time and contents. A missing directory means
// "no scripts yet" rather than an error.
func listScripts() []sqlScript {
	dir, err := scriptsDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]sqlScript, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		out = append(out, sqlScript{
			Name:     strings.TrimSuffix(entry.Name(), ".sql"),
			Text:     string(data),
			Modified: info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// renameScript moves a script to a new name without going through a temp
// buffer: read old, write new atomically, remove old. Renaming to the same
// (cleaned) name is a no-op.
func renameScript(oldName, newName string) error {
	oldPath, err := scriptPath(oldName)
	if err != nil {
		return err
	}
	newPath, err := scriptPath(newName)
	if err != nil {
		return err
	}
	if oldPath == newPath {
		return nil
	}
	data, err := os.ReadFile(oldPath)
	if err != nil {
		return err
	}
	if err := atomicWrite(newPath, data); err != nil {
		return err
	}
	if err := os.Remove(oldPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
