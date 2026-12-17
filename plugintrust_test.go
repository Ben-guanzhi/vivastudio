package main

// plugintrust_test.go — 市场专项第一批（2026-12-17）的安装链测试。
//
// 覆盖三件此前不成立的事：
//  1. 远端目录条目不得决定本地写盘路径（解析期拒绝 + 落盘前二次拒绝）；
//  2. 兼容窗口由设置决定，不再是 downloadPlugin 里硬编码的 true；
//  3. 信任根真的被装配：未配置时如实只做结构校验，装配失败即拒装，
//     配置了则签名运算确实跑过（篡改的签名被拒、合法签名放行到下一道门禁）。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ben-guanzhi/host-sdk/signature"
)

const h64 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// TestCatalogRefusesNamesThatEscapeInstallDir 是穿越测试：engine/version 会被
// pluginFileName 拼进 filepath.Join(dir, …)，而 Join 会清掉 `..`，所以一个
// 恶意目录能把 exe 写到插件目录之外。SHA-256 与签名都救不了这一点——
// 它们证明字节，不证明落点。
func TestCatalogRefusesNamesThatEscapeInstallDir(t *testing.T) {
	hostile := []struct {
		name string
		doc  string
	}{
		{"engine 带正斜杠穿越", `{"plugins":[{"engine":"evil/../../x","version":"1","url":"u","sha256":"` + h64 + `"}]}`},
		{"version 带穿越", `{"plugins":[{"engine":"mysql","version":"1.0/../poc","url":"u","sha256":"` + h64 + `"}]}`},
		{"version 是纯点", `{"plugins":[{"engine":"mysql","version":"..","url":"u","sha256":"` + h64 + `"}]}`},
		{"engine 是绝对路径", `{"plugins":[{"engine":"C:\\tools\\evil","version":"1","url":"u","sha256":"` + h64 + `"}]}`},
		{"engine 是保留名", `{"plugins":[{"engine":"my*sql","version":"1","url":"u","sha256":"` + h64 + `"}]}`},
		{"engine 含控制字符", `{"plugins":[{"engine":"my\u0007sql","version":"1","url":"u","sha256":"` + h64 + `"}]}`},
	}
	for _, tc := range hostile {
		if _, _, err := parsePluginCatalog([]byte(tc.doc)); err == nil {
			t.Errorf("%s：被接受了（应当整目录拒绝）", tc.name)
		}
	}
	// 反例：正常目录不能因为这道检查被误杀。版本号刻意不是 semver——
	// 这里挡的是路径，不是格式。
	ok := []string{
		`{"plugins":[{"engine":"mysql","version":"1.0.0","url":"u","sha256":"` + h64 + `"}]}`,
		`{"plugins":[{"engine":"clickhouse","version":"24.8.1.1","url":"u","sha256":"` + h64 + `"}]}`,
		`{"plugins":[{"engine":"duckdb","version":"1.0.0-rc1","url":"u","sha256":"` + h64 + `"}]}`,
		`{"plugins":[{"engine":"dm8","url":"u","sha256":"` + h64 + `"}]}`, // 无版本号：允许，落在插件目录内
	}
	for _, doc := range ok {
		if _, _, err := parsePluginCatalog([]byte(doc)); err != nil {
			t.Errorf("合法条目被拒：%v\n%s", err, doc)
		}
	}
}

// TestMarketShapeEngineNormalized 钉住两条形状的一致性：market 的 engine 此前
// 不小写归一（legacy 归一），同一份目录会因形状不同给出不同结果。
func TestMarketShapeEngineNormalized(t *testing.T) {
	doc := `{"components":[{"kind":"plugin","engine":" MySQL ","version":"1.0.0","os":"windows","arch":"amd64","url":"u","sha256":"` + h64 + `"}]}`
	entries, _, err := parsePluginCatalog([]byte(doc))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(entries) != 1 || entries[0].Engine != "mysql" {
		t.Fatalf("engine = %+v, 期望归一为 mysql", entries)
	}
	if _, ok := selectCatalogEntry(entries, "MySQL", "windows", "amd64"); !ok {
		t.Error("归一后按 MySQL 仍选不到条目")
	}
	// market 形状同样受穿越检查。
	bad := `{"components":[{"kind":"plugin","engine":"evil/..","version":"1","url":"u","sha256":"` + h64 + `"}]}`
	if _, _, err := parsePluginCatalog([]byte(bad)); err == nil {
		t.Error("market 形状的穿越条目被接受")
	}
}

// TestDownloadRefusesPathOutsideInstallDir 绕过解析层直接喂 downloadPlugin：
// 越界的名字必须拒绝，且不得先把文件写出去再报错。
func TestDownloadRefusesPathOutsideInstallDir(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte("payload that must never be written outside the plugin dir")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	sum := hexSHA(body)
	// engine 里带 `../`：Join 之后 final 落在 root 而不是 plugins。
	_, err := downloadPlugin(context.Background(), srv.Client(), catalogEntry{
		Engine: "x/../../escape", Version: "1", URL: srv.URL, SHA256: sum,
	}, dir, nil)
	if err == nil {
		t.Fatal("越界的落点被接受了")
	}
	if !strings.Contains(err.Error(), "不在插件目录") {
		t.Fatalf("错误应点名越界：%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "escape")); !os.IsNotExist(statErr) {
		t.Fatal("文件被写到了插件目录之外")
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 0 {
		t.Fatalf("拒绝后插件目录仍有残留：%v", left)
	}
}

// TestCompatWindowFollowsSetting 证明兼容窗口不再是硬编码 true：
// 关窗后缺信任包的条目被拒，开窗后同一条目走到下一道门禁（一致性检查）。
func TestCompatWindowFollowsSetting(t *testing.T) {
	body := []byte("bytes with a catalog-matching hash and no attestation")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	dir := t.TempDir()
	entry := catalogEntry{Engine: "mysql", Version: "1.0.0", URL: srv.URL, SHA256: hexSHA(body)}

	_, err := downloadPlugin(context.Background(), srv.Client(), entry, dir,
		&pluginTrust{compatOpen: false, verifier: structuralSignatureVerifier{}})
	if err == nil {
		t.Fatal("兼容窗口已关，缺信任包的条目仍被接受")
	}
	if !strings.Contains(err.Error(), "兼容窗口已关闭") {
		t.Fatalf("错误应点名兼容窗口：%v", err)
	}

	// 放行到下一道门禁：拒绝的理由必须换成一致性检查，才说明窗口真的开着。
	_, err = downloadPlugin(context.Background(), srv.Client(), entry, dir,
		&pluginTrust{compatOpen: true, verifier: structuralSignatureVerifier{}})
	if err == nil {
		t.Fatal("非一致性二进制被安装了（测试环境缺少 conforming plugin 时不该发生）")
	}
	if !strings.Contains(err.Error(), "一致性检查") {
		t.Fatalf("期望走到一致性检查，实际：%v", err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 0 {
		t.Fatalf("被拒的下载留下残留：%v", left)
	}
}

// TestTrustRootFailClosed 钉住装配的三种结局：没有信任根就说没做签名运算；
// 信任根读不出来就拒绝安装（且发生在下载之前）；读出来了验证器才进快照。
func TestTrustRootFailClosed(t *testing.T) {
	// 未配置：不做签名运算，但状态文案必须自己说清楚。
	none := capturePluginTrust("", false)
	if none.err != nil {
		t.Fatalf("未配置信任根不该是错误：%v", none.err)
	}
	if _, isStructural := none.verifier.(structuralSignatureVerifier); !isStructural {
		t.Fatalf("未配置信任根却拿到了非结构校验器：%T", none.verifier)
	}
	if !strings.Contains(none.status, "不做签名运算") {
		t.Fatalf("状态文案没有如实说明未验签：%q", none.status)
	}

	// 指向不存在的文件：错误 + 安装前拒绝。
	missing := capturePluginTrust(filepath.Join(t.TempDir(), "nope.json"), false)
	if missing.err == nil {
		t.Fatal("缺失的信任根被静默接受")
	}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	_, err := downloadPlugin(context.Background(), srv.Client(), catalogEntry{
		Engine: "mysql", Version: "1.0.0", URL: srv.URL, SHA256: h64,
	}, t.TempDir(), missing)
	if err == nil || !strings.Contains(err.Error(), "信任根未装配") {
		t.Fatalf("信任根坏掉时没有拒绝安装：%v", err)
	}
	if hits != 0 {
		t.Fatalf("信任根失败后仍下载了 %d 次（应当在下载之前就拒绝）", hits)
	}

	// 正常白名单：验证器进快照，且状态说"已装配"。
	dir := t.TempDir()
	_, key := testSigner(t, "publisher-a", "vivastudio")
	raw, err := json.Marshal(signature.AllowListDocument{Keys: []signature.KeyEntry{key}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "trust.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	good := capturePluginTrust(path, false)
	if good.err != nil || good.verifier == nil {
		t.Fatalf("合法信任根装配失败：%v / %v", good.err, good.verifier)
	}
	if !strings.Contains(good.status, "已装配") {
		t.Fatalf("状态文案异常：%q", good.status)
	}
}

// signedEntry 造一个带 Ed25519 信任包的下载条目：签名覆盖 artifact 字节。
func signedEntry(t *testing.T, signer signature.Signer, srvURL string, artifact []byte) catalogEntry {
	t.Helper()
	digest := signature.Digest(artifact)
	env := signer.Sign(artifact, []byte(`{"builder":"https://ci/build/1"}`))
	return catalogEntry{
		Engine: "mysql", Version: "1.0.0", URL: srvURL, SHA256: strings.TrimPrefix(digest, "sha256:"),
		Attestation: &catalogAttestation{
			ArtifactName: "viva-sqlplugin", ArtifactVersion: "1.0.0", Status: "VERIFIED",
			Signature: attestSignature{
				PayloadType: env.PayloadType, Payload: env.Payload, Signature: env.Signature,
				KeyID: env.KeyID, Algorithm: env.Algorithm, ArtifactDigest: env.ArtifactDigest,
			},
			SBOM:            catalogSBOM{Format: "cyclonedx-1.5", URI: "https://example.test/sbom.json", Digest: "sha256:" + strings.Repeat("b", 64)},
			Provenance:      catalogProvenance{BuilderID: "https://ci/build/1", SourceRepository: "https://example.test/repo", SourceRef: "refs/tags/v1.0.0", BuildInvocation: "go build"},
			DirectoryDigest: "sha256:" + strings.Repeat("d", 64),
		},
	}
}

// TestSignedInstallActuallyRunsSignatureMath 是这条链的"真接通"证明：
// 白名单外的 key 签的包必须被拒；白名单内的 key 签的包要一路走到下一道
// 门禁（一致性检查）——拒绝的理由换了，才说明签名真的算过而不是被跳过。
func TestSignedInstallActuallyRunsSignatureMath(t *testing.T) {
	signer, key := testSigner(t, "publisher-a", "vivastudio")
	other, otherKey := testSigner(t, "publisher-b", "vivastudio")

	dir := t.TempDir()
	trustPath := filepath.Join(dir, "trust.json")
	raw, err := json.Marshal(signature.AllowListDocument{Keys: []signature.KeyEntry{key}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trustPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	trust := capturePluginTrust(trustPath, false)
	if trust.err != nil {
		t.Fatal(trust.err)
	}

	artifact := []byte("plugin bytes, signed")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(artifact)
	}))
	defer srv.Close()
	installDir := t.TempDir()

	// 冒名：digest 与字节都对，签名来自白名单外的 key。
	forged := signedEntry(t, other, srv.URL, artifact)
	_, err = downloadPlugin(context.Background(), srv.Client(), forged, installDir, trust)
	if err == nil || !strings.Contains(err.Error(), "签名") {
		t.Fatalf("白名单外的签名被接受：%v", err)
	}
	left, _ := filepath.Glob(filepath.Join(installDir, "*"))
	if len(left) != 0 {
		t.Fatalf("被拒的包留下残留：%v", left)
	}

	// 合法签名：过了验签这一关，死在下一道门禁（本测试不构建真插件二进制）。
	valid := signedEntry(t, signer, srv.URL, artifact)
	_, err = downloadPlugin(context.Background(), srv.Client(), valid, installDir, trust)
	if err == nil {
		t.Fatal("期望停在一致性检查，却装成了")
	}
	if !strings.Contains(err.Error(), "一致性检查") {
		t.Fatalf("签名阶段没有放行（错误来自验签之前）：%v", err)
	}

	// otherKey 只用于证明两个 signer 是不同的 key（防止 fixture 造重）。
	if otherKey.KeyID == key.KeyID {
		t.Fatal("测试夹具造出了同一个 key，冒名用例无效")
	}
}

// TestTrustStatusTextIsHonest 钉住界面文案不得把"没验签"显示成"已验证"。
func TestTrustStatusTextIsHonest(t *testing.T) {
	if got := trustStatusText(nil); !strings.Contains(got, "未装配") {
		t.Fatalf("无快照时的文案：%q", got)
	}
	open := trustStatusText(capturePluginTrust("", false))
	if !strings.Contains(open, "不做签名运算") || !strings.Contains(open, "开（无信任包的条目仍可安装）") {
		t.Fatalf("默认策略文案不诚实：%q", open)
	}
	closed := trustStatusText(capturePluginTrust("", true))
	if !strings.Contains(closed, "关（缺信任包的条目一律拒装）") {
		t.Fatalf("关窗文案：%q", closed)
	}
	broken := trustStatusText(capturePluginTrust(filepath.Join(t.TempDir(), "missing.json"), false))
	if !strings.Contains(broken, "信任根装配失败") {
		t.Fatalf("失败文案：%q", broken)
	}
}

// TestProvenanceDoesNotClaimDirectoryDigestVerified 记录 L0 契约的事实：
// directoryDigest 是发布方构建目录的摘要（publishgate v2 最后一步算），
// 客户端只拿到单个文件，按契约无法复算——溯源面板要说它是溯源信息，
// 不能列成"已校验"的项。
func TestProvenanceDoesNotClaimDirectoryDigestVerified(t *testing.T) {
	text := pluginProvenanceText(catalogEntry{Attestation: &catalogAttestation{
		Status: "VERIFIED",
		Signature: attestSignature{
			Algorithm: "ED25519", ArtifactDigest: "sha256:" + strings.Repeat("a", 64),
		},
		DirectoryDigest: "sha256:" + strings.Repeat("d", 64),
	}})
	if !strings.Contains(text, "客户端无法复算") {
		t.Fatalf("目录摘要没有标注为不可复算：%q", text)
	}
	// 缺字段仍然显示为「—」，不冒充有值。
	if !strings.Contains(text, "—") {
		t.Fatalf("缺失字段没有如实显示：%q", text)
	}
}
