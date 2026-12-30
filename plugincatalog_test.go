package main

// plugincatalog_test.go — the plugin catalog and its download. The security
// contract is the one that matters: a file whose SHA-256 does not match the
// catalog must never take the final name, because the registry trusts that
// name.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePluginCatalog(t *testing.T) {
	good := `{"plugins":[
		{"engine":"MYSQL","version":"1.2.0","os":"windows","arch":"amd64",
		 "url":"https://example.test/p.exe","sha256":"` + strings.Repeat("a", 64) + `"}
	]}`
	entries, _, err := parsePluginCatalog([]byte(good))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d", len(entries))
	}
	e := entries[0]
	if e.Engine != "mysql" || e.OS != "windows" {
		t.Fatalf("entry not normalized: %+v", e)
	}
	// With no explicit args the engine name is the argument the generic
	// SQL plugin expects.
	if len(e.Args) != 1 || e.Args[0] != "mysql" {
		t.Fatalf("args = %v", e.Args)
	}
}

func TestParsePluginCatalogRefusesUnverifiable(t *testing.T) {
	cases := map[string]string{
		"no engine":  `{"plugins":[{"version":"1","url":"u","sha256":"` + strings.Repeat("a", 64) + `"}]}`,
		"no url":     `{"plugins":[{"engine":"mysql","sha256":"` + strings.Repeat("a", 64) + `"}]}`,
		"short hash": `{"plugins":[{"engine":"mysql","url":"u","sha256":"abc"}]}`,
		"non-hex":    `{"plugins":[{"engine":"mysql","url":"u","sha256":"` + strings.Repeat("z", 64) + `"}]}`,
	}
	for name, doc := range cases {
		if _, _, err := parsePluginCatalog([]byte(doc)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestParsePluginCatalogMetadataGate(t *testing.T) {
	hash := strings.Repeat("a", 64)
	good := `{"plugins":[{"engine":"mysql","url":"u","sha256":"` + hash + `",
		"protocolVersion":1,"dbcoreMinVersion":"v0.18.4","engines":["mysql","mariadb"]}]}`
	e, _, err := parsePluginCatalog([]byte(good))
	if err != nil {
		t.Fatalf("v1 metadata must be accepted: %v", err)
	}
	if e[0].ProtocolVersion == nil || *e[0].ProtocolVersion != 1 || e[0].DbcoreMinVersion != "v0.18.4" {
		t.Fatalf("metadata not retained: %+v", e[0])
	}

	// Negative cases: a plugin cannot claim an unsupported protocol, a
	// malformed minimum version, or an empty engine name.
	for name, doc := range map[string]string{
		"protocol v2":  `{"plugins":[{"engine":"mysql","url":"u","sha256":"` + hash + `","protocolVersion":2}]}`,
		"bad min ver":  `{"plugins":[{"engine":"mysql","url":"u","sha256":"` + hash + `","dbcoreMinVersion":"0.18"}]}`,
		"empty engine": `{"plugins":[{"engine":"mysql","url":"u","sha256":"` + hash + `","engines":[""]}]}`,
	} {
		if _, _, err := parsePluginCatalog([]byte(doc)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestSelectCatalogEntry(t *testing.T) {
	entries := []catalogEntry{
		{Engine: "mysql", OS: "linux", Arch: "amd64", URL: "l", SHA256: strings.Repeat("a", 64)},
		{Engine: "mysql", OS: "windows", Arch: "amd64", URL: "w", SHA256: strings.Repeat("b", 64)},
	}
	got, ok := selectCatalogEntry(entries, "mysql", "windows", "amd64")
	if !ok || got.URL != "w" {
		t.Fatalf("windows pick = %+v, ok=%v", got, ok)
	}
	got, ok = selectCatalogEntry(entries, "MYSQL", "linux", "amd64")
	if !ok || got.URL != "l" {
		t.Fatalf("linux pick = %+v, ok=%v", got, ok)
	}
	// A platform with no build must not silently take another one.
	if _, ok := selectCatalogEntry(entries, "mysql", "darwin", "arm64"); ok {
		t.Fatal("a missing platform matched")
	}
	if _, ok := selectCatalogEntry(entries, "postgres", "windows", "amd64"); ok {
		t.Fatal("a missing engine matched")
	}
}

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		current, candidate string
		want               bool
	}{
		{"", "1.0.0", true}, // nothing installed
		{"1.0.0", "1.0.1", true},
		{"1.0.1", "1.0.0", false},
		{"1.2", "1.10", true}, // numeric, not lexical
		{"1.2.0", "1.2", false},
		{"1.2.0", "1.2.0", false},     // equal is not newer
		{"1.2.0", "1.2.0-rc1", false}, // a pre-release does not read as newer
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.current, tc.candidate); got != tc.want {
			t.Errorf("isNewerVersion(%q,%q) = %v, want %v", tc.current, tc.candidate, got, tc.want)
		}
	}
}

func TestPluginFileName(t *testing.T) {
	got := pluginFileName(catalogEntry{Engine: "mysql", Version: "1.2.0", OS: "windows", Arch: "amd64"})
	if got != "viva-sqlplugin-mysql-1.2.0-windows-amd64.exe" {
		t.Fatalf("name = %q", got)
	}
	// A non-Windows build carries no extension.
	got = pluginFileName(catalogEntry{Engine: "mysql", Version: "1.2.0", OS: "linux", Arch: "arm64"})
	if got != "viva-sqlplugin-mysql-1.2.0-linux-arm64" {
		t.Fatalf("name = %q", got)
	}
}

// TestDownloadPluginVerifiesBeforeInstall is the security test: the served
// bytes do not match the catalog hash, so the download must fail AND leave
// no file under the final name.
func TestDownloadPluginVerifiesBeforeInstall(t *testing.T) {
	dir := t.TempDir()
	body := []byte("not the plugin you expected")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	entry := catalogEntry{
		Engine: "mysql", Version: "1.0.0", OS: "windows", Arch: "amd64",
		URL: srv.URL, SHA256: strings.Repeat("0", 64), // wrong on purpose
	}
	_, err := downloadPlugin(context.Background(), srv.Client(), entry, dir, nil)
	if err == nil {
		t.Fatal("a hash mismatch was accepted")
	}
	final := filepath.Join(dir, pluginFileName(entry))
	if _, statErr := os.Stat(final); !os.IsNotExist(statErr) {
		t.Fatalf("a corrupt download took the final name %s", final)
	}
	// And no temporary file is left behind either.
	left, _ := filepath.Glob(filepath.Join(dir, ".download-*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
}

// TestDownloadPluginInstallsVerifiedFile covers the happy path. The served
// bytes must be a REAL v1-conforming binary: the download now runs the
// marketplace gate (§3.5), so a hash-valid blob that cannot speak the wire
// protocol is refused.
func TestDownloadPluginInstallsVerifiedFile(t *testing.T) {
	if testing.Short() {
		t.Skip("the happy path builds a real plugin binary in -short")
	}
	dir := t.TempDir()
	body := buildConformingPlugin(t)
	sum := sha256.Sum256(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	entry := catalogEntry{
		Engine: "sqlite", Version: "1.0.0", OS: "windows", Arch: "amd64",
		URL: srv.URL, SHA256: hex.EncodeToString(sum[:]),
	}
	path, err := downloadPlugin(context.Background(), srv.Client(), entry, dir, nil)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read installed: %v", err)
	}
	if string(got) != string(body) {
		t.Fatal("the installed bytes differ from the served bytes")
	}
}

// TestDownloadPluginRefusesNonConformingBinary is the gate's reason to exist:
// bytes that match their catalog hash but do not answer the v1 wire contract
// are removed, not installed. A corrupted or counterfeit build with a stale
// hash cannot become a trusted plugin.
func TestDownloadPluginRefusesNonConformingBinary(t *testing.T) {
	if testing.Short() {
		t.Skip("the refusal path builds a fake binary in -short")
	}
	dir := t.TempDir()
	body := []byte("not a plugin, just bytes with a valid hash")
	sum := sha256.Sum256(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	entry := catalogEntry{
		Engine: "mysql", Version: "1.0.0", OS: "windows", Arch: "amd64",
		URL: srv.URL, SHA256: hex.EncodeToString(sum[:]),
	}
	_, err := downloadPlugin(context.Background(), srv.Client(), entry, dir, nil)
	if err == nil {
		t.Fatal("a hash-valid non-conforming binary was installed")
	}
	if !strings.Contains(err.Error(), "一致性检查") {
		t.Fatalf("error should name the conformance gate: %v", err)
	}
	final := filepath.Join(dir, pluginFileName(entry))
	if _, statErr := os.Stat(final); !os.IsNotExist(statErr) {
		t.Fatalf("the refused binary kept the final name %s", final)
	}
}

// buildConformingPlugin compiles plugin-runtime's conformance testplugin — the
// same binary the suite's own gate tests use — so the happy path exercises the
// real handshake, not a stub.
func buildConformingPlugin(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "testplugin.exe")
	// Resolve the conformance test plugin from the module cache, not a sibling
	// checkout (../plugin-runtime/...). A clean CI runner has no sibling repo,
	// so the old relative path failed there while passing on one workstation.
	// `go list -m` prints an empty Dir for a module not yet downloaded, so
	// download it explicitly first.
	if out, err := exec.Command("go", "mod", "download", "github.com/Ben-guanzhi/plugin-runtime").CombinedOutput(); err != nil {
		t.Fatalf("download plugin-runtime module: %v\n%s", err, out)
	}
	modDir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/Ben-guanzhi/plugin-runtime").Output()
	if err != nil {
		t.Fatalf("resolve plugin-runtime module: %v", err)
	}
	pkg := filepath.Join(strings.TrimSpace(string(modDir)), "conformance", "testplugin")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = pkg
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build conforming plugin: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(bin)
	if err != nil {
		t.Fatalf("read built plugin: %v", err)
	}
	return raw
}

// TestDownloadPluginRefusesHTTPError pins the status check: a 404 is a
// failure, not an empty plugin.
func TestDownloadPluginRefusesHTTPError(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	_, err := downloadPlugin(context.Background(), srv.Client(), catalogEntry{
		Engine: "mysql", Version: "1", URL: srv.URL, SHA256: strings.Repeat("0", 64),
	}, dir, nil)
	if err == nil {
		t.Fatal("a 404 was accepted")
	}
}

// TestCatalogForPlatform keeps only runnable builds, newest per engine — a
// marketplace must not offer a binary the user cannot install.
func TestCatalogForPlatform(t *testing.T) {
	entries := []catalogEntry{
		{Engine: "mysql", Version: "1.0.0", OS: "windows", Arch: "amd64", URL: "w1", SHA256: strings.Repeat("a", 64)},
		{Engine: "mysql", Version: "1.1.0", OS: "windows", Arch: "amd64", URL: "w2", SHA256: strings.Repeat("a", 64)},
		{Engine: "mysql", Version: "2.0.0", OS: "linux", Arch: "amd64", URL: "l", SHA256: strings.Repeat("a", 64)},
		{Engine: "postgres", Version: "1.0.0", OS: "windows", Arch: "arm64", URL: "a", SHA256: strings.Repeat("a", 64)},
	}
	got := catalogForPlatform(entries, "windows", "amd64")
	// mysql has two windows/amd64 builds: the newer 1.1.0 must win; the
	// linux build and the arm64-only postgres are not offered here.
	if len(got) != 1 || got[0].Engine != "mysql" || got[0].Version != "1.1.0" {
		t.Fatalf("windows/amd64 = %+v", got)
	}
	got = catalogForPlatform(entries, "windows", "arm64")
	if len(got) != 1 || got[0].Engine != "postgres" {
		t.Fatalf("windows/arm64 = %+v", got)
	}
	// A platform-agnostic entry (OS/Arch empty) applies everywhere and the
	// newest version wins.
	any := []catalogEntry{
		{Engine: "duckdb", Version: "1.0.0", URL: "d1", SHA256: strings.Repeat("a", 64)},
		{Engine: "duckdb", Version: "1.2.0", URL: "d2", SHA256: strings.Repeat("a", 64)},
	}
	got = catalogForPlatform(any, "windows", "amd64")
	if len(got) != 1 || got[0].Version != "1.2.0" {
		t.Fatalf("agnostic newest = %+v", got)
	}
}

func TestVersionFromPluginPath(t *testing.T) {
	cases := map[string]string{
		`viva-sqlplugin-mysql-1.2.0-windows-amd64.exe`: "1.2.0",
		`viva-sqlplugin-postgres-2.0-linux-arm64`:      "2.0",
		`C:\custom\myplugin.exe`:                       "",
	}
	for path, want := range cases {
		if got := versionFromPluginPath(path); got != want {
			t.Errorf("versionFromPluginPath(%q) = %q, want %q", path, got, want)
		}
	}
}

// ---- v4 #13 市场 2.5：信任包 ----

// attestationJSON 生成一份合法信任包（VERIFIED，artifactDigest 与 d 一致）的 JSON 片段。
func attestationJSON(digestHex string) string {
	return `,"attestation":{
		"artifactName":"viva-sqlplugin","artifactVersion":"1.0.0",
		"signature":{"payloadType":"application/vnd.in-toto+json",
			"payload":"eyJhIjoxfQ","signature":"c2ln","keyId":"key-1",
			"algorithm":"COSIGN_ECDSA_P256","artifactDigest":"sha256:` + digestHex + `"},
		"sbom":{"format":"cyclonedx-1.5","uri":"https://example.test/sbom.json",
			"digest":"sha256:` + strings.Repeat("b", 64) + `"},
		"provenance":{"builderId":"https://ci/build/1","sourceRepository":"https://example.test/repo",
			"sourceRef":"refs/tags/v1.0.0","buildInvocation":"go build",
			"materialDigests":["sha256:` + strings.Repeat("c", 64) + `"]},
		"directoryDigest":"sha256:` + strings.Repeat("d", 64) + `",
		"status":"VERIFIED"
	}`
}

func TestParsePluginCatalogAttestationValid(t *testing.T) {
	hash := strings.Repeat("a", 64)
	doc := `{"plugins":[{"engine":"mysql","url":"u","sha256":"` + hash + `"` + attestationJSON(hash) + `}]}`
	entries, _, err := parsePluginCatalog([]byte(doc), true)
	if err != nil {
		t.Fatalf("valid attestation rejected: %v", err)
	}
	a := entries[0].Attestation
	if a == nil || a.Status != "VERIFIED" || a.Signature.ArtifactDigest != "sha256:"+hash {
		t.Fatalf("attestation not retained: %+v", a)
	}
	if a.Provenance.BuilderID == "" || a.SBOM.Format != "cyclonedx-1.5" {
		t.Fatalf("provenance/sbom not retained: %+v", a)
	}
}

func TestParsePluginCatalogAttestationRejectsMalformed(t *testing.T) {
	hash := strings.Repeat("a", 64)
	makeDoc := func(att string) string {
		return `{"plugins":[{"engine":"mysql","url":"u","sha256":"` + hash + `"` + att + `}]}`
	}
	badDigest := strings.Replace(attestationJSON(hash), "sha256:"+hash, "sha256:xyz", 1)
	badStatus := strings.Replace(attestationJSON(hash), `"VERIFIED"`, `"BOGUS"`, 1)
	badEnum := strings.Replace(attestationJSON(hash), `"COSIGN_ECDSA_P256"`, `"HOME_MADE"`, 1)
	for name, doc := range map[string]string{
		"bad artifactDigest": makeDoc(badDigest),
		"bad status":         makeDoc(badStatus),
		"bad algorithm":      makeDoc(badEnum),
		"missing signature":  makeDoc(`, "attestation":{"artifactName":"x","artifactVersion":"1","status":"VERIFIED"}`),
	} {
		if _, _, err := parsePluginCatalog([]byte(doc)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestVerifyAttestation(t *testing.T) {
	hash := strings.Repeat("a", 64)
	valid := func() *catalogAttestation {
		return &catalogAttestation{
			ArtifactName: "viva-sqlplugin", ArtifactVersion: "1.0.0", Status: "VERIFIED",
			Signature: attestSignature{
				PayloadType: "application/vnd.in-toto+json", Payload: "e30",
				Signature: "c2ln", KeyID: "key-1", Algorithm: "COSIGN_ECDSA_P256",
				ArtifactDigest: "sha256:" + hash,
			},
			SBOM:            catalogSBOM{Format: "cyclonedx-1.5", URI: "u", Digest: "sha256:" + strings.Repeat("b", 64)},
			Provenance:      catalogProvenance{BuilderID: "b", SourceRepository: "r", SourceRef: "s", BuildInvocation: "i"},
			DirectoryDigest: "sha256:" + strings.Repeat("d", 64),
		}
	}

	// 合法 VERIFIED：验证通过（无注入验证器时只做结构校验）。
	if err := verifyAttestation(nil, valid(), hash, "mysql", false, nil); err != nil {
		t.Fatalf("valid VERIFIED rejected: %v", err)
	}

	// 摘要被篡改：artifactDigest 与实际下载文件不一致 -> 拒收。
	tampered := valid()
	tampered.Signature.ArtifactDigest = "sha256:" + strings.Repeat("f", 64)
	if err := verifyAttestation(nil, tampered, hash, "mysql", false, nil); err == nil {
		t.Fatal("tampered artifactDigest was accepted")
	}

	// INVALID / UNVERIFIED 一律拒收。
	for _, status := range []string{"INVALID", "UNVERIFIED"} {
		bad := valid()
		bad.Status = status
		if err := verifyAttestation(nil, bad, hash, "mysql", true, nil); err == nil {
			t.Errorf("status %s was accepted", status)
		}
	}

	// UNSIGNED：兼容窗口内放行，窗口关闭后拒收。
	unsigned := valid()
	unsigned.Status = "UNSIGNED"
	if err := verifyAttestation(nil, unsigned, hash, "mysql", true, nil); err != nil {
		t.Fatalf("UNSIGNED rejected inside compat window: %v", err)
	}
	if err := verifyAttestation(nil, unsigned, hash, "mysql", false, nil); err == nil {
		t.Fatal("UNSIGNED accepted after compat window closed")
	}

	// 没有信任包：同样遵守 compat 开关。
	if err := verifyAttestation(nil, nil, hash, "mysql", true, nil); err != nil {
		t.Fatalf("absent bundle rejected inside compat window: %v", err)
	}
	if err := verifyAttestation(nil, nil, hash, "mysql", false, nil); err == nil {
		t.Fatal("absent bundle accepted after compat window closed")
	}
}

// countingVerifier 记录 Verify 是否被调用，用于钉住"注入验证器"契约。
type countingVerifier struct{ calls int }

func (v *countingVerifier) Verify(_ context.Context, _ *catalogAttestation, _ string) error {
	v.calls++
	return nil
}

// TestVerifyAttestationInjectedVerifier 钉住：VERIFIED 时注入的实现必须被调用。
func TestVerifyAttestationInjectedVerifier(t *testing.T) {
	hash := strings.Repeat("a", 64)
	bundle := &catalogAttestation{
		ArtifactName: "viva-sqlplugin", ArtifactVersion: "1.0.0", Status: "VERIFIED",
		Signature: attestSignature{
			PayloadType: "application/vnd.in-toto+json", Payload: "e30", Signature: "c2ln",
			KeyID: "key-1", Algorithm: "COSIGN_ECDSA_P256", ArtifactDigest: "sha256:" + hash,
		},
		SBOM:            catalogSBOM{Format: "cyclonedx-1.5", URI: "u", Digest: "sha256:" + strings.Repeat("b", 64)},
		Provenance:      catalogProvenance{BuilderID: "b", SourceRepository: "r", SourceRef: "s", BuildInvocation: "i"},
		DirectoryDigest: "sha256:" + strings.Repeat("d", 64),
	}
	// 用真实的 context 类型定义一个验证器，检查是否被调用。
	v := &countingVerifier{}
	old := activeSignatureVerifier
	activeSignatureVerifier = v
	defer func() { activeSignatureVerifier = old }()
	if err := verifyAttestation(nil, bundle, hash, "mysql", false, nil); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if v.calls != 1 {
		t.Fatalf("injected verifier called %d times, want 1", v.calls)
	}
}

// TestFetchPluginCatalog parses a catalog served over HTTP.
func TestFetchPluginCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"plugins":[
			{"engine":"postgres","version":"2.0","os":"linux","arch":"amd64",
			 "url":"https://example.test/p","sha256":"` + strings.Repeat("a", 64) + `"}
		]}`))
	}))
	defer srv.Close()
	entries, _, err := fetchPluginCatalog(context.Background(), srv.Client(), srv.URL, false)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(entries) != 1 || entries[0].Engine != "postgres" {
		t.Fatalf("entries = %+v", entries)
	}
}

// ---- T5.1：market 目录（components[]，kind 判别 plugin|extension） ----

func TestParseMarketCatalogMixedKinds(t *testing.T) {
	hash := strings.Repeat("a", 64)
	doc := `{"components":[
		{"kind":"plugin","engine":"mysql","version":"1.4.2",
		 "url":"https://example.test/p.exe","sha256":"` + hash + `"},
		{"kind":"extension","metadata":{"id":"com.bengz.ext.ddl-viewer","name":"DDL Viewer","version":"1.2.0","vendor":"bengz","license":"Apache-2.0"},
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension",
		   "metadata":{"id":"com.bengz.ext.ddl-viewer","name":"DDL Viewer","version":"1.2.0","vendor":"bengz","license":"Apache-2.0"},
		   "spec":{"host":">=3.2.0 <5.0.0","runtime":"inproc",
		     "entrypoints":[{"type":"catalog-object-provider","id":"ddl-viewer","impl":"inproc:github.com/Ben-guanzhi/TableProGo/extensions/ddlviewer#New"}],
		     "permissions":["net:db","fs:read-config"],
		     "uninstall":{"dataPolicy":"export-then-preserve","requiresNoActiveConnection":false}}}}
	]}`
	entries, comps, err := parsePluginCatalog([]byte(doc))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(entries) != 1 || entries[0].Engine != "mysql" {
		t.Fatalf("plugin entries = %+v", entries)
	}
	// 扩展条目进 marketComponents 而不是下载列表。
	if len(comps) != 2 {
		t.Fatalf("components = %d, want 2 (plugin + extension)", len(comps))
	}
	ext := comps[1]
	if ext.Kind != marketKindExtension {
		t.Fatalf("kind = %q", ext.Kind)
	}
	if ext.Manifest == nil || ext.Manifest.Spec.Runtime != "inproc" {
		t.Fatalf("extension manifest missing or wrong runtime: %+v", ext.Manifest)
	}
}

func TestParseMarketCatalogRefusesBadExtension(t *testing.T) {
	hash := strings.Repeat("a", 64)
	cases := map[string]string{
		// extension 不得携带下载字段——它不是下载件。
		"extension with url": `{"components":[{"kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		 "url":"https://x.test/a.zip","sha256":"` + hash + `",
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		   "spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"inproc:p#F"}],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}]}`,
		// manifest runtime 必须是 inproc（扩展随宿主编译）。
		"extension runtime process": `{"components":[{"kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		   "spec":{"runtime":"process","entrypoints":[{"type":"sql-action","id":"x","impl":"process:bin"}],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}]}`,
		// impl 前缀必须与 runtime 一致。
		"extension impl mismatch": `{"components":[{"kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		   "spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"process:bin"}],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}]}`,
		// 权限必须落在封闭词表内。
		"extension bad permission": `{"components":[{"kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		   "spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"inproc:p#F"}],"permissions":["net:evil"],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}]}`,
		// plugin 缺 sha256。
		"plugin without sha256": `{"components":[{"kind":"plugin","engine":"mysql","url":"https://x.test/p.exe"}]}`,
		// plugin 不得携带 manifest。
		"plugin with manifest": `{"components":[{"kind":"plugin","engine":"mysql","url":"https://x.test/p.exe","sha256":"` + hash + `",
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},"spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"inproc:p#F"}],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}]}`,
		// 未知 kind。
		"unknown kind": `{"components":[{"kind":"wasm","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"}}]}`,
	}
	for name, doc := range cases {
		if _, _, err := parsePluginCatalog([]byte(doc)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestExtensionDetailTextShowsHistoryAndPermissions(t *testing.T) {
	_ = strings.Repeat("a", 64)
	doc := `{"components":[
		{"kind":"extension","metadata":{"id":"com.bengz.ext.foo","name":"Foo","version":"1.2.0","vendor":"v","license":"MIT"},
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.foo","name":"Foo","version":"1.2.0","vendor":"v","license":"MIT"},
		   "spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"inproc:p#F"}],"permissions":["net:db"],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}},
		{"kind":"extension","metadata":{"id":"com.bengz.ext.foo","name":"Foo","version":"1.1.0","vendor":"v","license":"MIT"},
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.foo","name":"Foo","version":"1.1.0","vendor":"v","license":"MIT"},
		   "spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"inproc:p#F"}],"permissions":["net:db","fs:read-config"],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}
	]}`
	_, comps, err := parsePluginCatalog([]byte(doc))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(comps) != 2 {
		t.Fatalf("components = %d", len(comps))
	}
	got := extensionDetailText(comps[0], comps)
	if !strings.Contains(got, "1.2.0") || !strings.Contains(got, "1.1.0") {
		t.Errorf("detail missing version history: %q", got)
	}
	// newest first：1.2.0 应排在 1.1.0 之前。
	if strings.Index(got, "1.2.0") > strings.Index(got, "1.1.0") {
		t.Errorf("version history not newest first: %q", got)
	}
	if !strings.Contains(got, "net:db") {
		t.Errorf("detail missing newest version permissions: %q", got)
	}
	// 详情展示的是 newest（1.2.0）的权限；fs:read-config 属于 1.1.0，
	// 如实不冒充。
	if strings.Contains(got, "fs:read-config") {
		t.Errorf("detail must not show older version permissions: %q", got)
	}
}
