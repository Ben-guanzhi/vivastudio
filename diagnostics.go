package main

// diagnostics.go — the About pane's diagnostics section.
//
// Plan 9 /proc/status and Vitess /debug/vschema shape this: expose the small,
// safe facts that explain what the client is doing (cache signature hash,
// protocol handshake, declared capabilities) and NEVER the sensitive material
// (credentials, host/user/path, user SQL text). The cache signature is hashed
// so the raw host/user/file identity is not printed; the generation is a
// content hash, safe to show short.
//
// "Not supported" and "unverified" are explicit, never an empty list
// masquerading as "there are none" (CLAUDE.md iron rule 2).

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

// cacheSignatureHash shortens a catalog signature to a stable fingerprint.
// The raw signature contains host/user/file; only the hash is shown.
func cacheSignatureHash(sig string) string {
	sum := sha256.Sum256([]byte(sig))
	return hex.EncodeToString(sum[:])[:12]
}

// shortGeneration renders a content-addressed catalog generation for display.
func shortGeneration(gen string) string {
	g := strings.TrimPrefix(gen, "sha256:")
	if g == "" {
		return tr("未知")
	}
	if len(g) > 12 {
		g = g[:12]
	}
	return g
}

// diagnosticsLines returns the About pane's diagnostics lines for the active
// connection. It reads only model state and the catalog cache; no SQL is
// executed and no profile credential/host/user is included.
func diagnosticsLines(m *model) []string {
	conn := m.activeConn()
	if conn == nil {
		return []string{
			tr("协议: 未连接"),
			tr("缓存签名: 无连接"),
			tr("能力: 无连接"),
		}
	}
	var lines []string

	// Protocol: the plugin handshake the host speaks, or the built-in driver.
	if conn.pluginConn != nil || conn.pluginPath != "" {
		lines = append(lines, fmt.Sprintf(tr("协议: %s v%d（插件 %s）"),
			plugindriver.ProtocolName, plugindriver.ProtocolVersion, filepath.Base(conn.pluginPath)))
	} else {
		lines = append(lines, tr("协议: 内置驱动"))
	}

	// Cache: signature fingerprint + content generation when the entry is valid.
	sig := catalogSignature(conn.Profile)
	hash := cacheSignatureHash(sig)
	cache := loadCatalogCache()
	if entry, ok := cache[conn.Profile.Name]; ok && entry.Signature == sig {
		lines = append(lines, fmt.Sprintf(tr("缓存签名: %s · 缓存代: %s（命中）"),
			hash, shortGeneration(entry.Generation)))
	} else {
		lines = append(lines, fmt.Sprintf(tr("缓存签名: %s · 未命中缓存"), hash))
	}

	// Declared capabilities: explicit unsupported / unverified, never empty.
	kind := normalizeKind(conn.Profile.Kind)
	caps, known := engineCapabilityTable[kind]
	if !known {
		lines = append(lines, tr("能力: 未验证（该引擎不在能力表）"))
	} else {
		var names []string
		for _, c := range capabilityOrder {
			if caps.Has(c) {
				names = append(names, tr(capabilityLabel(c)))
			}
		}
		if len(names) == 0 {
			lines = append(lines, tr("能力: 不支持（无已声明能力）"))
		} else {
			lines = append(lines, fmt.Sprintf(tr("能力: %s"), strings.Join(names, ", ")))
		}
	}

	// Transaction-state probe: whether the engine has a verified server-side
	// read-back and what the model last observed (safe facts only).
	if _, ok := txProbeFor(conn.Profile.Kind); ok {
		if obs, fresh := m.txObservationFor(conn); fresh {
			lines = append(lines, fmt.Sprintf(tr("事务探针: 有 · 上次读回: %s"), txStateLabel(obs.State)))
		} else {
			lines = append(lines, tr("事务探针: 有 · 尚未读回"))
		}
	} else {
		lines = append(lines, tr("事务探针: 无（该引擎未验证服务端读回）"))
	}
	return lines
}
