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
	"regexp"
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
	// v4 #13 市场 2.5：可选的供应链信任包（L0 契约
	// workspace-spec/schema/supply-chain-attestation.schema.json 与
	// workspace-spec/proto/attestation.proto）。下载键 plugDlKey 只保留可比较的
	// 标量字段；信任包由 model 单独携带，不进 effect key。
	//
	// 兼容窗口：目录缺省 attestation 时按 UNSIGNED 处理；只有在
	// parsePluginCatalog(..., requireAttestation) 为真时才拒收。一个周期后
	// 调用方把开关打开，市场即默认要求签名。
	Attestation *catalogAttestation `json:"attestation,omitempty"`
}

// catalogAttestation 是 AttestationBundle 在目录里的可见形状，字段与 L0 schema 同名。
type catalogAttestation struct {
	ArtifactName    string            `json:"artifactName"`
	ArtifactVersion string            `json:"artifactVersion"`
	Signature       attestSignature   `json:"signature"`
	SBOM            catalogSBOM       `json:"sbom"`
	Provenance      catalogProvenance `json:"provenance"`
	DirectoryDigest string            `json:"directoryDigest"`
	Status          string            `json:"status"`
}

// attestSignature 对应 SignatureEnvelope（不在此实现密码学，见 verifyAttestation）。
type attestSignature struct {
	PayloadType    string `json:"payloadType"`
	Payload        string `json:"payload"`
	Signature      string `json:"signature"`
	KeyID          string `json:"keyId"`
	Algorithm      string `json:"algorithm"`
	ArtifactDigest string `json:"artifactDigest"`
}

// catalogSBOM 对应 SBOMReference；摘要把文档钉住，防止 SBOM 被掉包。
type catalogSBOM struct {
	Format string `json:"format"`
	URI    string `json:"uri"`
	Digest string `json:"digest"`
}

// catalogProvenance 对应 ProvenanceAssertion，字段与 L0 schema 同名。
type catalogProvenance struct {
	BuilderID        string   `json:"builderId"`
	SourceRepository string   `json:"sourceRepository"`
	SourceRef        string   `json:"sourceRef"`
	BuildInvocation  string   `json:"buildInvocation"`
	MaterialDigests  []string `json:"materialDigests,omitempty"`
}

// pluginCatalog is the catalog document.
type pluginCatalog struct {
	Plugins []catalogEntry `json:"plugins"`
}

// parsePluginCatalog reads and validates a catalog. Every entry must name an
// engine, a URL and a SHA-256: an entry that cannot be verified is not
// offered at all, because a download without a hash is a code-execution
// path with no check on it.
//
// v4 #13：requireAttestation 是可选的唯一兼容开关（一个周期窗口）。默认 false，
// 让尚未携带信任包的既有目录继续可用；调用方传入 true 时，缺少 attestation 的
// 条目被拒收。无论开关如何，一旦声明了 attestation，其结构都必须通过校验。
func parsePluginCatalog(data []byte, requireAttestation ...bool) ([]catalogEntry, error) {
	strict := len(requireAttestation) > 0 && requireAttestation[0]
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
		// v4 #13：信任包结构校验。缺省时按 UNSIGNED 处理，只有在兼容窗口关闭后
		// （strict=true）才拒收；一旦声明则字段必须齐全、摘要格式合法。
		if err := validateCatalogAttestation(e.Attestation, strict, e.Engine); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// sha256DigestPattern 是 L0 契约中 sha256:<64 位小写十六进制> 的统一形状。
var sha256DigestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// attestationPayloadTypes / attestationAlgorithms / attestationSBOMFormats /
// attestationStatuses 与 L0 schema 的 enum 一一对应；拒绝凭空发明的类型。
var (
	attestationPayloadTypes = map[string]bool{
		"application/vnd.in-toto+json":             true,
		"application/vnd.dev.sigstore.bundle+json": true,
	}
	attestationAlgorithms = map[string]bool{
		"COSIGN_ECDSA_P256": true,
		"COSIGN_RSA_PSS":    true,
		"IN_TOTO_DSSE":      true,
		// P5 T5.2：L0 契约为离线分发增补的算法，目录结构校验同步放行。
		"ED25519": true,
	}
	attestationSBOMFormats = map[string]bool{
		"cyclonedx-1.5": true,
		"spdx-2.3":      true,
	}
	attestationStatuses = map[string]bool{
		"VERIFIED": true, "UNSIGNED": true, "INVALID": true, "UNVERIFIED": true,
	}
)

// validateCatalogAttestation 按 L0 schema 校验信任包的必填字段、枚举与摘要格式。
// 注意：这里只做结构校验，不做签名数学（见 verifyAttestation 的说明）。
func validateCatalogAttestation(a *catalogAttestation, strict bool, engine string) error {
	if a == nil {
		if strict {
			return fmt.Errorf("插件目录 %s 缺少 attestation（市场已要求签名验证）", engine)
		}
		return nil // 兼容窗口：未声明的旧条目按 UNSIGNED 放行
	}
	if a.ArtifactName == "" || a.ArtifactVersion == "" {
		return fmt.Errorf("插件目录 %s 的 attestation 缺少 artifactName/artifactVersion", engine)
	}
	if !attestationStatuses[a.Status] {
		return fmt.Errorf("插件目录 %s 的 attestation status %q 非法", engine, a.Status)
	}
	s := a.Signature
	if !attestationPayloadTypes[s.PayloadType] || !attestationAlgorithms[s.Algorithm] {
		return fmt.Errorf("插件目录 %s 的 attestation 签名类型/算法非法", engine)
	}
	if s.Payload == "" || s.Signature == "" || s.KeyID == "" {
		return fmt.Errorf("插件目录 %s 的 attestation 签名缺少必填字段", engine)
	}
	if !sha256DigestPattern.MatchString(s.ArtifactDigest) {
		return fmt.Errorf("插件目录 %s 的 attestation artifactDigest 格式非法", engine)
	}
	if !attestationSBOMFormats[a.SBOM.Format] || a.SBOM.URI == "" {
		return fmt.Errorf("插件目录 %s 的 attestation sbom 非法", engine)
	}
	if !sha256DigestPattern.MatchString(a.SBOM.Digest) {
		return fmt.Errorf("插件目录 %s 的 attestation sbom.digest 格式非法", engine)
	}
	p := a.Provenance
	if p.BuilderID == "" || p.SourceRepository == "" || p.SourceRef == "" || p.BuildInvocation == "" {
		return fmt.Errorf("插件目录 %s 的 attestation provenance 缺少必填字段", engine)
	}
	for _, d := range p.MaterialDigests {
		if !sha256DigestPattern.MatchString(strings.TrimSpace(d)) {
			return fmt.Errorf("插件目录 %s 的 attestation materialDigests 格式非法", engine)
		}
	}
	if !sha256DigestPattern.MatchString(a.DirectoryDigest) {
		return fmt.Errorf("插件目录 %s 的 attestation directoryDigest 格式非法", engine)
	}
	return nil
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
