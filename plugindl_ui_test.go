package main

// plugindl_ui_test.go — v4 #13 市场 2.5：溯源展示的纯格式化函数。
// 诚实原则：缺字段显示「—」，没有信任包就如实说 UNSIGNED，不编造。

import (
	"strings"
	"testing"
)

func TestPluginProvenanceTextNoAttestation(t *testing.T) {
	got := pluginProvenanceText(catalogEntry{Engine: "mysql"})
	if !strings.Contains(got, "UNSIGNED") {
		t.Fatalf("missing attestation must be reported honestly: %q", got)
	}
}

func TestPluginProvenanceTextFormatsBundle(t *testing.T) {
	e := catalogEntry{
		Engine:  "mysql",
		Version: "1.0.0",
		Attestation: &catalogAttestation{
			ArtifactName:    "viva-sqlplugin",
			ArtifactVersion: "1.0.0",
			Status:          "VERIFIED",
			Signature: attestSignature{
				Algorithm:      "COSIGN_ECDSA_P256",
				ArtifactDigest: "sha256:" + strings.Repeat("a", 64),
			},
			SBOM: catalogSBOM{
				Format: "cyclonedx-1.5",
				URI:    "https://example.test/sbom.json",
				Digest: "sha256:" + strings.Repeat("b", 64),
			},
			Provenance: catalogProvenance{
				BuilderID:        "https://github.com/actions/run/1",
				SourceRepository: "https://github.com/example/repo",
				SourceRef:        "refs/tags/v1.0.0",
				BuildInvocation:  "go build ./cmd/viva-sqlplugin",
				MaterialDigests:  []string{"sha256:" + strings.Repeat("c", 64)},
			},
			DirectoryDigest: "sha256:" + strings.Repeat("d", 64),
		},
	}
	got := pluginProvenanceText(e)
	for _, want := range []string{
		"VERIFIED", "https://github.com/actions/run/1", "refs/tags/v1.0.0",
		"cyclonedx-1.5", "https://example.test/sbom.json", "COSIGN_ECDSA_P256",
		"sha256:" + strings.Repeat("a", 64),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("provenance text missing %q:\n%s", want, got)
		}
	}
	// 缺字段（payload/keyId 不该展示）如实省略；构建材料必须出现。
	if !strings.Contains(got, "构建材料") {
		t.Errorf("material digests not shown:\n%s", got)
	}
}

func TestPluginProvenanceTextMissingFieldsShowDash(t *testing.T) {
	// 声明了信任包但 provenance 为空时，展示「—」而不是空白或 0。
	got := pluginProvenanceText(catalogEntry{
		Attestation: &catalogAttestation{Status: "UNSIGNED"},
	})
	if !strings.Contains(got, "—") {
		t.Fatalf("missing fields must show a dash: %q", got)
	}
}

// ---- T5.1：扩展条目详情（版本历史 + 权限） ----

func TestExtensionDetailTextNoPermissionsHonest(t *testing.T) {
	// 权限未声明即无——ADR-001 R8：如实写「无（默认拒绝）」，不冒充有权限。
	_, comps, err := parsePluginCatalog([]byte(`{"components":[
		{"kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		   "spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"inproc:p#F"}],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}
	]}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := extensionDetailText(comps[0], comps)
	if !strings.Contains(got, "无（默认拒绝）") {
		t.Errorf("undeclared permissions must be honest: %q", got)
	}
	if strings.Contains(got, "net:") {
		t.Errorf("undeclared permission must not be invented: %q", got)
	}
}

func TestExtensionDetailTextShowsEntrypoints(t *testing.T) {
	_, comps, err := parsePluginCatalog([]byte(`{"components":[
		{"kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension","metadata":{"id":"com.bengz.ext.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
		   "spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"inproc:p#F"},{"type":"log-sink","id":"y","impl":"inproc:q#G"}],"permissions":["ui:notify"],"uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}
	]}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := extensionDetailText(comps[0], comps)
	if !strings.Contains(got, "sql-action") || !strings.Contains(got, "log-sink") {
		t.Errorf("entrypoints missing:\n%s", got)
	}
	if !strings.Contains(got, "ui:notify") {
		t.Errorf("declared permission missing:\n%s", got)
	}
}
