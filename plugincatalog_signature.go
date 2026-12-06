package main

// Ed25519 签名验证器（P5 T5.2 接线）。
//
// 市场安装路径一直留着一个注入钩子 activeSignatureVerifier，注释里写着
// 「真正的签名验证由注入的实现完成，本机不内置」。P5 把 L0 的算法枚举扩到
// Ed25519 之后，这个钩子有了标准库就能实现的选项：离线分发只需要一把公钥，
// 不需要 cosign 工具链。于是这里给一个**默认实现** —— 仍然通过注入使用
// （activeSignatureVerifier 保持包级变量），但装配处不再无话可说。
//
// 边界没变：本文件不做密钥管理策略，公钥白名单由调用方从磁盘/设置读进来
// （LoadAllowList）；签名覆盖 digest + payload，由 host-sdk/signature 实现。

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/Ben-guanzhi/host-sdk/signature"
)

// ed25519Verifier 把 host-sdk/signature 的校验适配到市场的
// SignatureVerifier 接口。算法不是 ED25519 时明确报不支持，不放行。
type ed25519Verifier struct {
	allow *signature.AllowList
}

// NewEd25519Verifier 用一份白名单构造验证器并注入为当前进程的验证器。
// 返回错误时调用方应当拒绝继续安装，而不是退回到「只做结构校验」。
func NewEd25519Verifier(allow *signature.AllowList) error {
	if allow == nil || allow.Empty() {
		return fmt.Errorf("签名白名单为空：拒绝在未配置信任根的情况下安装")
	}
	activeSignatureVerifier = ed25519Verifier{allow: allow}
	return nil
}

func (v ed25519Verifier) Verify(_ context.Context, bundle *catalogAttestation, artifactDigest string) error {
	if bundle == nil {
		return fmt.Errorf("信任包为空")
	}
	env := signature.Envelope{
		PayloadType:    bundle.Signature.PayloadType,
		Payload:        bundle.Signature.Payload,
		Signature:      bundle.Signature.Signature,
		KeyID:          bundle.Signature.KeyID,
		Algorithm:      bundle.Signature.Algorithm,
		ArtifactDigest: bundle.Signature.ArtifactDigest,
	}
	// 这里验的是签名本身（覆盖 digest + payload）；digest 与下载字节一致的
	// 核对在 verifyAttestation 里已经做过，两处都过才算数。
	if err := signature.VerifyEnvelope(v.allow, env); err != nil {
		return fmt.Errorf("签名校验失败: %w", err)
	}
	return nil
}

// allowListFile 是落盘的信任根文件（AllowListDocument 的 JSON）。
type allowListFile = signature.AllowListDocument

// LoadAllowList 从磁盘读一份公钥白名单。格式见 host-sdk/signature：
//
//	{"keys":[{"keyId":"...","algorithm":"ED25519","publicKey":"<base64>","source":"..."}]}
func LoadAllowList(path string) (*signature.AllowList, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读信任根 %s: %w", path, err)
	}
	var doc allowListFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("信任根 %s 不是合法 JSON: %w", path, err)
	}
	allow, err := signature.NewAllowList(doc.Keys)
	if err != nil {
		return nil, fmt.Errorf("信任根 %s: %w", path, err)
	}
	return allow, nil
}
