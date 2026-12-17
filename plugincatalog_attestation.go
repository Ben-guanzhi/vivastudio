package main

// plugincatalog_attestation.go — 市场 2.5（v4 #13）安装时的签名验证。
//
// L0 契约（workspace-spec/schema/supply-chain-attestation.schema.json、
// workspace-spec/proto/attestation.proto）定义了 AttestationBundle 的形状。
// 哈希证明字节没变，信任包证明来源、构建者与签名——安装时两者都要过。
//
// 重要边界：本文件不做密码学。payloadType/payload/signature 仅做结构校验，
// 真正的签名验证（cosign / in-toto）由注入的 SignatureVerifier 完成；本机
// 实现不内置验证器。注入的验证器为 nil 时只做结构一致性检查（兼容窗口），
// 这一点在日志/注释中明示，绝不把它宣传成「已验证签名」。

import (
	"context"
	"fmt"
	"strings"
)

// SignatureVerifier 是真正的签名验证钩子。生产环境应注入一个基于 cosign /
// in-toto 的实现（例如调用 sigstore 验证 bundle 并核对身份），本仓库不提供
// 默认实现，避免自造密码学（架构 v4 §八）。
type SignatureVerifier interface {
	// Verify 检查 bundle 的签名是否由可信身份签发、payload 是否完整。
	// artifactHash 是下载文件已经校验过的 sha256:<hex>。
	Verify(ctx context.Context, bundle *catalogAttestation, artifactDigest string) error
}

// structuralSignatureVerifier 是注入验证器为 nil 时的默认行为：不宣称签名有效，
// 但确认结构自洽。它刻意不做任何签名数学。
type structuralSignatureVerifier struct{}

func (structuralSignatureVerifier) Verify(_ context.Context, bundle *catalogAttestation, artifactDigest string) error {
	if bundle == nil {
		return fmt.Errorf("信任包为空")
	}
	if !strings.EqualFold(bundle.Signature.ArtifactDigest, artifactDigest) {
		return fmt.Errorf("信任包 signature.artifactDigest %q 与下载文件 %q 不一致",
			bundle.Signature.ArtifactDigest, artifactDigest)
	}
	// 结构校验在 parsePluginCatalog 已完成；这里只保证不把「未验签」说成「已验签」。
	return nil
}

// activeSignatureVerifier 是当前进程注入的验证器；nil 表示只做结构校验。
// 用包级变量而不是参数，便于调用方（产品装配处）一次性注入，也便于测试。
var activeSignatureVerifier SignatureVerifier

// verifyAttestation 在安装路径上执行 fail-closed 判定：
//   - 无信任包：仅当 compat 允许（兼容窗口）时按 UNSIGNED 放行；
//   - status INVALID / UNVERIFIED：一律拒绝；
//   - status UNSIGNED：仅当 compat 允许时放行；
//   - status VERIFIED：artifactDigest 必须等于下载文件的 sha256:<hex>，
//     sbom / provenance 字段齐全，并交给传进来的签名验证器。
//
// verifier 为 nil 时退回进程级注入的 activeSignatureVerifier，仍为 nil 才只做
// 结构一致性。安装路径不再走这条退路：市场专项起验证器随策略快照显式传入，
// effect worker 不在工作线程读包级变量（plugAttestation 的同一份 race 教训，
// 见 BUILD.md 2026-12-15）。
//
// artifactHash 接受 64 位 hex 或 sha256:<hex> 两种写法，统一成后者比较。
func verifyAttestation(ctx context.Context, bundle *catalogAttestation, artifactHash, engine string, compat bool, verifier SignatureVerifier) error {
	digest := normalizeDigest(artifactHash)
	switch {
	case bundle == nil || bundle.Status == "UNSIGNED":
		if !compat {
			return fmt.Errorf("插件 %s 没有可验证的签名信任包（兼容窗口已关闭）", engine)
		}
		return nil
	case bundle.Status == "INVALID", bundle.Status == "UNVERIFIED":
		return fmt.Errorf("插件 %s 的信任包状态为 %s，拒绝安装", engine, bundle.Status)
	case bundle.Status != "VERIFIED":
		return fmt.Errorf("插件 %s 的信任包状态 %q 未知，拒绝安装", engine, bundle.Status)
	}

	// VERIFIED：结构自洽 + 摘要一致 + 注入验证器（若有）。
	if err := validateCatalogAttestation(bundle, false, engine); err != nil {
		return err
	}
	if !strings.EqualFold(bundle.Signature.ArtifactDigest, digest) {
		return fmt.Errorf("插件 %s 的信任包 artifactDigest %q 与下载文件 %q 不一致",
			engine, bundle.Signature.ArtifactDigest, digest)
	}
	if verifier == nil {
		verifier = activeSignatureVerifier
	}
	if verifier == nil {
		verifier = structuralSignatureVerifier{}
	}
	if err := verifier.Verify(ctx, bundle, digest); err != nil {
		return fmt.Errorf("插件 %s 签名验证失败：%w", engine, err)
	}
	return nil
}

// normalizeDigest 把 64 位裸 hex 与 sha256:<hex> 统一成后者；无法识别的输入
// 原样返回，交给后续比较失败（fail-closed）。
func normalizeDigest(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if sha256DigestPattern.MatchString(s) {
		return s
	}
	if len(s) == 64 && isHexString(s) {
		return "sha256:" + s
	}
	return s
}

func isHexString(s string) bool {
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}
