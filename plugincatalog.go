package main

// plugincatalog.go — the plugin catalog and its download, the client's half
// of DBeaver's driver manager.
//
// The client ships one generic SQL plugin binary and registers it per
// engine, but until now every path was typed by hand. A catalog is a small
// JSON document naming, per engine and platform, a download URL and the
// SHA-256 the file must have. Nothing is fetched unless the user names a
// catalog URL: a desktop client must not phone home on its own.
//
// The security-critical half is the hash: a download is verified BEFORE it
// takes the final name, so a truncated or tampered file can never be
// registered as a plugin.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// catalogEntry is one downloadable plugin build.
type catalogEntry struct {
	Engine  string `json:"engine"`
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	// Args are the arguments the host passes the plugin binary; empty means
	// the engine name, which is what the generic SQL plugin expects.
	Args []string `json:"args,omitempty"`
	// Marketplace conformance metadata (workspace-spec/plugin-protocol/PROTOCOL-v1.md).
	// Optional for backward compatibility with existing catalogs; when present
	// the values are validated below so an entry cannot claim a protocol it
	// does not implement. A missing value is treated as "unspecified", not as
	// a silently asserted v1 claim.
	ProtocolVersion  *int     `json:"protocolVersion,omitempty"`
	DbcoreMinVersion string   `json:"dbcoreMinVersion,omitempty"`
	Engines          []string `json:"engines,omitempty"`
}

// pluginCatalog is the catalog document.
type pluginCatalog struct {
	Plugins []catalogEntry `json:"plugins"`
}

// parsePluginCatalog reads and validates a catalog. Every entry must name an
// engine, a URL and a SHA-256: an entry that cannot be verified is not
// offered at all, because a download without a hash is a code-execution
// path with no check on it.
func parsePluginCatalog(data []byte) ([]catalogEntry, error) {
	var doc pluginCatalog
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("解析插件目录：%w", err)
	}
	out := make([]catalogEntry, 0, len(doc.Plugins))
	for i, e := range doc.Plugins {
		e.Engine = strings.ToLower(strings.TrimSpace(e.Engine))
		e.OS = strings.ToLower(strings.TrimSpace(e.OS))
		e.Arch = strings.ToLower(strings.TrimSpace(e.Arch))
		e.URL = strings.TrimSpace(e.URL)
		e.SHA256 = strings.ToLower(strings.TrimSpace(e.SHA256))
		if e.Engine == "" {
			return nil, fmt.Errorf("插件目录第 %d 项没有 engine", i+1)
		}
		if e.URL == "" {
			return nil, fmt.Errorf("插件目录 %s 没有下载地址", e.Engine)
		}
		if len(e.SHA256) != 64 {
			return nil, fmt.Errorf("插件目录 %s 的 sha256 不是 64 位十六进制", e.Engine)
		}
		if _, err := hex.DecodeString(e.SHA256); err != nil {
			return nil, fmt.Errorf("插件目录 %s 的 sha256 非法：%w", e.Engine, err)
		}
		if len(e.Args) == 0 {
			e.Args = []string{e.Engine}
		}
		// Marketplace metadata: validate only when declared. v1 is additive
		// only — a non-v1 protocol version is refused here so a plugin cannot
		// enter the market claiming an unsupported protocol.
		if e.ProtocolVersion != nil && *e.ProtocolVersion != 1 {
			return nil, fmt.Errorf("插件目录 %s 声明了协议版本 %d，市场只接受 v1", e.Engine, *e.ProtocolVersion)
		}
		if e.DbcoreMinVersion != "" && !validSemver(e.DbcoreMinVersion) {
			return nil, fmt.Errorf("插件目录 %s 的 dbcoreMinVersion %q 不是合法版本号", e.Engine, e.DbcoreMinVersion)
		}
		for _, eng := range e.Engines {
			if strings.TrimSpace(eng) == "" {
				return nil, fmt.Errorf("插件目录 %s 的 engines 含空引擎名", e.Engine)
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// validSemver accepts the "major.minor.patch" spelling used by dbcore tags
// (an optional leading v is tolerated). It is deliberately strict: a malformed
// minimum version would make the compatibility gate meaningless.
func validSemver(s string) bool {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if s == "" {
		return false
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}

// selectCatalogEntry picks the entry for one engine on one platform. The
// platform match is exact: offering a Windows binary on Linux would install
// something that cannot run.
func selectCatalogEntry(entries []catalogEntry, engine, goos, goarch string) (catalogEntry, bool) {
	engine = strings.ToLower(strings.TrimSpace(engine))
	for _, e := range entries {
		if e.Engine != engine {
			continue
		}
		if e.OS != "" && !strings.EqualFold(e.OS, goos) {
			continue
		}
		if e.Arch != "" && !strings.EqualFold(e.Arch, goarch) {
			continue
		}
		return e, true
	}
	return catalogEntry{}, false
}

// pluginFileName is the name a downloaded build takes. The version and
// platform are in it so two builds never overwrite each other.
func pluginFileName(e catalogEntry) string {
	name := fmt.Sprintf("viva-sqlplugin-%s-%s", e.Engine, e.Version)
	if e.OS != "" {
		name += "-" + e.OS
	}
	if e.Arch != "" {
		name += "-" + e.Arch
	}
	if e.OS == "windows" {
		name += ".exe"
	}
	return name
}

// verifyFileHash checks a file against the catalog's SHA-256.
func verifyFileHash(path, want string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("SHA-256 不匹配：期望 %s，实际 %s", want, got)
	}
	return nil
}

// isNewerVersion reports whether candidate is newer than current by dotted
// numeric segments. A segment that is not a number counts as 0, so a build
// tag like "1.2.0-rc1" does not read as newer than "1.2.0".
func isNewerVersion(current, candidate string) bool {
	cv, ok1 := parseVersion(candidate)
	cr, ok2 := parseVersion(current)
	if !ok1 {
		return false
	}
	if !ok2 {
		return true // nothing installed yet
	}
	for i := 0; i < len(cv) || i < len(cr); i++ {
		var a, b int
		if i < len(cr) {
			a = cr[i]
		}
		if i < len(cv) {
			b = cv[i]
		}
		if b != a {
			return b > a
		}
	}
	return false
}

// parseVersion splits a dotted version into numbers. It reports false when
// the string carries no numeric segment at all.
func parseVersion(v string) ([]int, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, false
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	seenNumber := false
	for _, p := range parts {
		// Take the leading digits; "0-rc1" reads as 0.
		digits := ""
		for _, r := range p {
			if r < '0' || r > '9' {
				break
			}
			digits += string(r)
		}
		n := 0
		if digits != "" {
			n, _ = strconv.Atoi(digits)
			seenNumber = true
		}
		out = append(out, n)
	}
	return out, seenNumber
}

// catalogForPlatform narrows a catalog to the entries usable on one
// platform, keeping the newest version per engine. A marketplace shows what
// can actually run here — offering a Linux binary to Windows users is worse
// than offering nothing, because install would fail late.
func catalogForPlatform(entries []catalogEntry, goos, goarch string) []catalogEntry {
	best := map[string]catalogEntry{}
	for _, e := range entries {
		if e.OS != "" && !strings.EqualFold(e.OS, goos) {
			continue
		}
		if e.Arch != "" && !strings.EqualFold(e.Arch, goarch) {
			continue
		}
		cur, ok := best[e.Engine]
		if !ok || isNewerVersion(cur.Version, e.Version) {
			best[e.Engine] = e
		}
	}
	out := make([]catalogEntry, 0, len(best))
	for _, e := range best {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Engine < out[j].Engine })
	return out
}

// versionFromPluginPath reads the version out of a download filename
// ("viva-sqlplugin-mysql-1.2.0-windows-amd64.exe" -> "1.2.0"). A custom
// path outside the download scheme yields "" — an unknown installed version
// is reported as such, never guessed.
func versionFromPluginPath(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), ".exe")
	const prefix = "viva-sqlplugin-"
	if !strings.HasPrefix(base, prefix) {
		return ""
	}
	parts := strings.Split(base[len(prefix):], "-")
	if len(parts) < 2 {
		return ""
	}
	// parts = [engine, version, os?, arch?]. The version is the second part.
	return parts[1]
}

// pluginInstallDir is where downloaded builds live: a plugins folder beside
// the profiles, so the whole user state moves together.
func pluginInstallDir() (string, error) {
	dir, err := profileDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "plugins"), nil
}
