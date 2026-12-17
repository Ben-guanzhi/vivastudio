package main

// P5 T5.2 接线测试：市场安装路径的签名验证器换成真的 Ed25519 之后，
// 篡改的包必须被拒，白名单外的 key 必须被拒。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ben-guanzhi/host-sdk/signature"
)

func testSigner(t *testing.T, keyID, source string) (signature.Signer, signature.KeyEntry) {
	t.Helper()
	seed, pub, err := signature.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := signature.NewSigner(keyID, seed)
	if err != nil {
		t.Fatal(err)
	}
	return *s, signature.KeyEntry{
		KeyID: keyID, Algorithm: signature.AlgorithmEd25519,
		PublicKey: base64.StdEncoding.EncodeToString(pub), Source: source,
	}
}

// signedCatalog 造一份目录文档：一个 mysql 条目，带着 Ed25519 签名信任包，
// 条目 sha256 与产物字节一致（市场安装路径的形状）。
func signedCatalog(t *testing.T, artifact []byte, env signature.Envelope) string {
	t.Helper()
	att := `,"attestation":{
		"artifactName":"viva-sqlplugin","artifactVersion":"1.0.0",
		"signature":{"payloadType":"` + env.PayloadType + `",
			"payload":"` + env.Payload + `","signature":"` + env.Signature + `",
			"keyId":"` + env.KeyID + `","algorithm":"` + env.Algorithm + `",
			"artifactDigest":"` + env.ArtifactDigest + `"},
		"sbom":{"format":"cyclonedx-1.5","uri":"https://example.test/sbom.json",
			"digest":"sha256:` + strings.Repeat("b", 64) + `"},
		"provenance":{"builderId":"https://ci/build/1","sourceRepository":"https://example.test/repo",
			"sourceRef":"refs/tags/v1.0.0","buildInvocation":"go build"},
		"directoryDigest":"sha256:` + strings.Repeat("d", 64) + `",
		"status":"VERIFIED"
	}`
	return `{"plugins":[{"engine":"mysql","url":"u","sha256":"` + hexSHA(artifact) + `"` + att + `}]}`
}

func hexSHA(b []byte) string {
	return strings.TrimPrefix(signature.Digest(b), "sha256:")
}

func withVerifier(t *testing.T, v SignatureVerifier) {
	t.Helper()
	old := activeSignatureVerifier
	activeSignatureVerifier = v
	t.Cleanup(func() { activeSignatureVerifier = old })
}

func TestEd25519VerifierAcceptsAndRefuses(t *testing.T) {
	signer, key := testSigner(t, "publisher-a", "vivastudio")
	allow, err := signature.NewAllowList([]signature.KeyEntry{key})
	if err != nil {
		t.Fatal(err)
	}
	withVerifier(t, ed25519Verifier{allow: allow})

	artifact := []byte("plugin bytes")
	env := signer.Sign(artifact, []byte(`{"builder":"ci"}`))
	entries, _, err := parsePluginCatalog([]byte(signedCatalog(t, artifact, env)), true)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	digest := signature.Digest(artifact)
	if err := verifyAttestation(context.Background(), entries[0].Attestation, digest, "mysql", false, nil); err != nil {
		t.Fatalf("合法签名被拒: %v", err)
	}

	// 换一个 digest：签名覆盖的内容对不上 —— 拒。
	if err := verifyAttestation(context.Background(), entries[0].Attestation, signature.Digest([]byte("tampered")), "mysql", false, nil); err == nil {
		t.Error("篡改后的 digest 被接受")
	}
}

func TestEd25519VerifierRefusesUnknownKey(t *testing.T) {
	signer, key := testSigner(t, "publisher-a", "")
	allow, _ := signature.NewAllowList([]signature.KeyEntry{key})
	withVerifier(t, ed25519Verifier{allow: allow})

	env := signer.Sign([]byte("x"), []byte("{}"))
	env.KeyID = "intruder"
	entries, _, err := parsePluginCatalog([]byte(signedCatalog(t, []byte("x"), env)), true)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := verifyAttestation(context.Background(), entries[0].Attestation, signature.Digest([]byte("x")), "mysql", false, nil); err == nil {
		t.Error("白名单外的 key 被接受")
	}
}

// 空名单拒绝接线 —— 没配信任根就不能"验签"。
func TestNewEd25519VerifierRefusesEmptyAllowList(t *testing.T) {
	empty, _ := signature.NewAllowList(nil)
	if err := NewEd25519Verifier(empty); err == nil {
		t.Error("空名单接进了验证器")
	}
}

func TestLoadAllowList(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trust.json")
	_, key := testSigner(t, "publisher-a", "vivastudio")
	raw, err := json.Marshal(signature.AllowListDocument{Keys: []signature.KeyEntry{key}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	allow, err := LoadAllowList(path)
	if err != nil {
		t.Fatalf("LoadAllowList: %v", err)
	}
	if allow.Empty() {
		t.Error("读进来的白名单是空的")
	}
	if _, err := LoadAllowList(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("缺文件被静默接受")
	}
}
