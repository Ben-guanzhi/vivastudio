package main

// plugintrust.go — 市场安装链的信任根装配与兼容窗口策略。
//
// 状态：市场专项第一批（2026-12-17）。Ed25519 验证器早已写好，但
// NewEd25519Verifier/LoadAllowList 没有任何生产调用点，downloadPlugin 又把
// compat 硬编码成 true——实际永远只跑结构一致性检查。本文件把这条链接上：
// 设置里给出信任根文件才做签名运算，没给就明说没做；兼容窗口从硬编码变成
// 用户可关的开关。
//
// 边界：策略在窗口线程抓取，以指针快照进 effect key，worker 只读自己的快照
// （plugAttestation 的同一份数据竞争教训，见 BUILD.md 2026-12-15）。
// 装配失败一律 fail-closed：不退回结构校验，而是拒绝安装。

import (
	"strings"
)

// pluginTrust 是一次安装所用策略的不可变快照。
type pluginTrust struct {
	// verifier 为 nil 时 verifyAttestation 只做结构一致性（不宣称已验签）。
	verifier SignatureVerifier
	// compatOpen 是兼容窗口：目录条目没有信任包时是否放行。
	compatOpen bool
	// status 是给用户看的一句话，说明**实际**做了什么校验。
	status string
	// err 非空表示信任根装配失败：安装路径必须拒绝，而不是降级。
	err error
}

// capturePluginTrust 读设置并装配信任根。只在窗口线程调用（它会注入包级
// 验证器）；下载 effect 使用返回的快照，不再回读模型字段或全局变量。
func capturePluginTrust(allowPath string, requireSignature bool) *pluginTrust {
	t := &pluginTrust{compatOpen: !requireSignature}
	allowPath = strings.TrimSpace(allowPath)
	if allowPath == "" {
		// 显式钉成结构校验器：即使别处注入过验证器，未配置信任根的这次安装
		// 也不能假装「已验签」。
		t.verifier = structuralSignatureVerifier{}
		t.status = "未配置信任根：只校验下载文件的 SHA-256 与信任包结构，不做签名运算"
		return t
	}
	allow, err := LoadAllowList(allowPath)
	if err != nil {
		t.err = err
		t.status = "信任根读取失败，已拒绝安装"
		return t
	}
	if err := NewEd25519Verifier(allow); err != nil {
		t.err = err
		t.status = "信任根未接受，已拒绝安装"
		return t
	}
	// 快照刚注入的验证器：worker 读快照，不读包级变量。
	t.verifier = activeSignatureVerifier
	t.status = "Ed25519 信任根已装配：安装时校验签名与制品摘要"
	return t
}

// trustStatusText 把策略快照翻成界面文案。没有快照时如实说「未装配」，
// 不把它显示成「校验通过」。
func trustStatusText(t *pluginTrust) string {
	if t == nil {
		return "未装配信任策略：按默认兼容窗口处理"
	}
	var lines []string
	if t.err != nil {
		lines = append(lines, tr("信任根装配失败")+": "+t.err.Error())
	} else {
		lines = append(lines, t.status)
	}
	if t.compatOpen {
		lines = append(lines, tr("兼容窗口")+": "+tr("开（无信任包的条目仍可安装）"))
	} else {
		lines = append(lines, tr("兼容窗口")+": "+tr("关（缺信任包的条目一律拒装）"))
	}
	return strings.Join(lines, " · ")
}
