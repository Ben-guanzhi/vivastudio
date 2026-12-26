package main

// connectdiag.go — turning a connection failure into an actionable message.
//
// A raw driver error tells a user WHAT broke ("dial tcp ... connection
// refused") but not WHAT TO DO. The kernel's dberror.Classify covers the
// statement-level failures (duplicate key, deadlock, timeout); a CONNECTION
// failure has a different set — auth, host, port, database, TLS, tunnel,
// proxy — and that is what this file names.
//
// The classifier is engine-independent: it reads the whole error chain and
// matches the wording real drivers use. An unrecognised error still gets a
// useful answer (the raw text plus "check the profile") rather than silence.

import (
	"errors"
	"strings"

	"github.com/Ben-guanzhi/dbcore/dberror"
)

// connectDiagnosis is one classified failure: a short category and the next
// action the user can actually take.
type connectDiagnosis struct {
	Category string
	Hint     string
}

// diagnoseConnectError classifies a connection failure and writes the
// actionable hint. It never returns an empty Hint: an unknown error still
// tells the user to check host, port and credentials.
func diagnoseConnectError(err error, kind string) connectDiagnosis {
	if err == nil {
		return connectDiagnosis{Category: "unknown", Hint: tr("检查连接参数后重试。")}
	}
	text := errorChainText(err)

	// The transport failures come first: a wrong port cannot be fixed by
	// changing a password.
	var promptErr *sshHostKeyPromptError
	switch {
	case errors.As(err, &promptErr):
		return connectDiagnosis{Category: "ssh-hostkey",
			Hint: tr("首次连接该 SSH 主机，请核对弹窗中的指纹后决定是否信任。")}
	case errors.Is(err, errSSHHostKeyMismatch) || errors.Is(err, errSSHHostKeyRevoked):
		// The way back is deleting a line, so the hint says where the file is.
		hint := tr("SSH 主机密钥与 known_hosts 中已记录的不一致：拒绝连接以防中间人攻击；确认服务器换钥后先备份并移除 known_hosts 中对应旧行再重连。")
		if path, perr := sshKnownHostsPath(); perr == nil {
			hint += " (" + path + ")"
		}
		return connectDiagnosis{Category: "ssh-hostkey", Hint: hint}
	case errors.Is(err, errSSHHostKeyUnreadable):
		return connectDiagnosis{Category: "ssh-hostkey",
			Hint: tr("known_hosts 无法读取或格式有误，为安全起见不发起连接：请修正该文件（OpenSSH 格式，每行一台主机）后重试。")}
	case containsAny(text, "no such host", "name or service not known", "unknown host", "dns", "lookup "):
		return connectDiagnosis{Category: "host",
			Hint: tr("主机名无法解析：检查「主机」是否拼写正确，或 DNS 是否可用。")}
	case containsAny(text, "connection refused", "connectex", "dial tcp", "i/o timeout", "connection timed out"):
		if strings.Contains(text, "timeout") || strings.Contains(text, "timed out") {
			return connectDiagnosis{Category: "network",
				Hint: tr("连接超时：检查主机/端口、防火墙，以及是否需要代理或 SSH 隧道。")}
		}
		return connectDiagnosis{Category: "port",
			Hint: tr("端口不通：检查端口是否正确、服务是否已启动、防火墙是否放行。")}
	case containsAny(text, "ssl", "tls", "certificate", "x509", "handshake failure"):
		return connectDiagnosis{Category: "tls",
			Hint: tr("TLS 握手失败：检查 SSL 模式与证书/CA 路径；自签名服务可用 require，验证链需 verify-ca。")}
	case containsAny(text, "unknown database", "database does not exist",
		" does not exist", "doesn't exist", "invalid catalog", "unknown catalog"):
		return connectDiagnosis{Category: "database",
			Hint: tr("数据库/目录不存在：检查「数据库」名；右键连接「浏览数据库」可查看服务器上实际有哪些。")}
	case containsAny(text, "socks", "proxy", "407 proxy"):
		return connectDiagnosis{Category: "proxy",
			Hint: tr("代理连接失败：检查代理主机/端口与凭据；确认代理允许 CONNECT 到目标地址。")}
	case containsAny(text, "ssh", "bastion", "jump host", "ssh agent", "agent"):
		return connectDiagnosis{Category: "tunnel",
			Hint: tr("隧道失败：检查 SSH 主机/用户/认证；Agent 模式需先 ssh-add 载入私钥。")}
	case containsAny(text, "authentication failed", "access denied", "password authentication failed",
		"invalid credentials", "login failed", "auth failed", "permission denied (publickey)"):
		return connectDiagnosis{Category: "auth",
			Hint: tr("认证失败：检查用户名/密码；私钥或 SSH Agent 身份是否匹配，代理凭据是否需要更新。")}
	}

	// The kernel's statement-level classes still apply when they happen during
	// connect (a post-connect statement in an init hook, for instance).
	code := dberror.Classify(err)
	switch code {
	case dberror.Timeout:
		return connectDiagnosis{Category: "network", Hint: tr("操作超时：检查网络延迟与服务器负载。")}
	case dberror.ConnectionBroken:
		return connectDiagnosis{Category: "network", Hint: tr("连接被中断：服务器可能已重启，稍后重连。")}
	case dberror.Canceled:
		return connectDiagnosis{Category: "canceled", Hint: tr("连接被取消：重试即可。")}
	}

	hint := tr("未识别的连接错误：检查主机、端口、用户名与数据库名后重试；原始错误见下方。")
	if kind != "" {
		hint += " (" + kind + ")"
	}
	return connectDiagnosis{Category: "unknown", Hint: hint}
}

// errorChainText joins every message in an error chain, upper-cased once so
// the pattern table can stay lower-case.
func errorChainText(err error) string {
	var b strings.Builder
	for e := err; e != nil; e = errors.Unwrap(e) {
		b.WriteString(e.Error())
		b.WriteByte('\n')
	}
	return strings.ToLower(b.String())
}

// containsAny reports whether text has any of the (lower-case) needles.
func containsAny(text string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(text, n) {
			return true
		}
	}
	return false
}

// connectFailureMessage is the user-facing line: the category, the action,
// and the original error so nothing is hidden.
func connectFailureMessage(err error, kind string) string {
	d := diagnoseConnectError(err, kind)
	return tr("连接失败") + " [" + d.Category + "] " + d.Hint + "\n" + err.Error()
}
