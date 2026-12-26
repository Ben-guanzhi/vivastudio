package main

// app_kv.go — the Redis key/value console: scans, admin actions, stream and
// element edits, and the raw command line.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// startKVScan arms one keyspace page. Forward navigation pushes the current
// cursor onto the back stack; a fresh pattern or a restart resets it.
func (m *model) startKVScan(cursor uint64, push bool) {
	conn := m.activeConn()
	if conn == nil || m.kvLoading {
		return
	}
	if m.kvPattern == "" {
		m.kvPattern = "*"
	}
	if push {
		m.kvPrevCursor = append(m.kvPrevCursor, m.kvCursor)
	}
	m.gen++
	m.kvScanKey = kvScanKey{conn: conn, pattern: m.kvPattern, cursor: cursor, count: 100, gen: m.gen}
	m.kvLoading = true
	m.kvErr = ""
	m.requestRepaint()
}

// kvPrevPage walks back one page (the stack's last cursor), if any.
func (m *model) kvPrevPage() {
	if len(m.kvPrevCursor) == 0 {
		return
	}
	prev := m.kvPrevCursor[len(m.kvPrevCursor)-1]
	m.kvPrevCursor = m.kvPrevCursor[:len(m.kvPrevCursor)-1]
	m.startKVScan(prev, false)
}

// kvSelectKey reads the selected key's bounded value.
func (m *model) kvSelectKey(key string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	m.kvSel = key
	m.gen++
	m.kvValueKey = kvValueKey{conn: conn, key: key, gen: m.gen}
	m.kvValueLoading = true
	m.requestRepaint()
}

// armKVAdmin validates and arms one key-admin operation.
func (m *model) armKVAdmin(op, key, arg string) {
	conn := m.activeConn()
	if conn == nil || key == "" {
		return
	}
	m.gen++
	m.kvAdminKey = kvAdminKey{conn: conn, op: op, key: key, arg: arg, gen: m.gen}
	m.requestRepaint()
}

// submitKVRename applies the rename dialog.
func (m *model) submitKVRename() {
	target := strings.TrimSpace(m.kvRenameText)
	if target == "" || target == m.kvSel {
		m.kvRenameOpen = false
		return
	}
	m.kvRenameOpen = false
	m.armKVAdmin("rename", m.kvSel, target)
}

// submitKVTTL applies the TTL dialog: a number of seconds, 0 or negative
// persists the key (the driver's SetTTL answers <=0 with PERSIST).
func (m *model) submitKVTTL() {
	m.kvTTLOpen = false
	text := strings.TrimSpace(m.kvTTLText)
	if text == "" {
		return
	}
	m.armKVAdmin("ttl", m.kvSel, text)
}

// parseStreamFields splits a "name=value, name=value" text into stream fields;
// a malformed pair is skipped rather than aborting the append.
func parseStreamFields(text string) []dbcore.RedisField {
	var out []dbcore.RedisField
	for _, pair := range strings.Split(text, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		out = append(out, dbcore.RedisField{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
	}
	return out
}

// armKVElement fires one element-level operation on the worker.
func (m *model) armKVElement(k kvElemKey) {
	conn := m.activeConn()
	if conn == nil || k.key == "" {
		return
	}
	k.conn = conn
	m.gen++
	k.gen = m.gen
	m.kvElemKey = k
	m.kvElemApplying = true
	m.requestRepaint()
}

// submitKVElement applies the element edit/add dialog.
func (m *model) submitKVElement() {
	if m.kvElemApplying {
		return
	}
	if strings.TrimSpace(m.kvElemValue) == "" && m.kvElemOp == "edit" && m.kvSelKind != dbcore.RedisStream {
		m.kvElemErr = tr("值不能为空")
		m.requestRepaint()
		return
	}
	m.kvElemOpen = false
	switch m.kvSelKind {
	case dbcore.RedisStr:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "key", id: m.kvSel, column: "value", value: m.kvElemValue})
	case dbcore.RedisHash:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "field", id: m.kvElemID, column: "value", value: m.kvElemValue})
	case dbcore.RedisList:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "index", id: m.kvElemID, column: "value", value: m.kvElemValue})
	case dbcore.RedisZSet:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "member", id: m.kvElemID, column: "score", value: m.kvElemValue})
	default:
		return
	}
}

// submitKVElementAdd applies the add dialog per key type: hash/zset overwrite
// (SetElement is add-or-update), set/stream append rows (AppendRow).
func (m *model) submitKVElementAdd() {
	if m.kvElemApplying {
		return
	}
	m.kvElemOpen = false
	switch m.kvSelKind {
	case dbcore.RedisSet:
		m.armKVElement(kvElemKey{op: "append", key: m.kvSel, rowKind: string(dbcore.RedisSet), id: strings.TrimSpace(m.kvElemID)})
	case dbcore.RedisStream:
		m.armKVElement(kvElemKey{op: "append", key: m.kvSel, rowKind: string(dbcore.RedisStream), id: strings.TrimSpace(m.kvElemID), fields: m.kvElemFields})
	case dbcore.RedisHash:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "field", id: strings.TrimSpace(m.kvElemID), column: "value", value: m.kvElemValue})
	case dbcore.RedisZSet:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "member", id: strings.TrimSpace(m.kvElemID), column: "score", value: m.kvElemValue})
	}
}

// armKVElementDelete fires the two-step confirmed element delete.
func (m *model) armKVElementDelete(identity, id string) {
	m.kvElemDeletePending = ""
	m.armKVElement(kvElemKey{op: "delete", key: m.kvSel, identity: identity, id: id})
}

// tokenizeCommand splits a Redis command line into args. It is quote-aware:
// a double-quoted or single-quoted run is one arg (quotes stripped); any
// whitespace otherwise separates args. Unterminated quotes take the rest.
func tokenizeCommand(line string) []string {
	var args []string
	var cur strings.Builder
	inDQ, inSQ := false, false
	flush := func() {
		if cur.Len() > 0 {
			args = append(args, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(line); i++ {
		ch := line[i]
		switch {
		case inDQ:
			if ch == '"' {
				inDQ = false
			} else {
				cur.WriteByte(ch)
			}
		case inSQ:
			if ch == '\'' {
				inSQ = false
			} else {
				cur.WriteByte(ch)
			}
		case ch == '"':
			inDQ = true
		case ch == '\'':
			inSQ = true
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			flush()
		default:
			cur.WriteByte(ch)
		}
	}
	flush()
	return args
}

// submitKVCommand runs the console input as one raw Redis command.
func (m *model) submitKVCommand() {
	conn := m.activeConn()
	if conn == nil || m.kvCmdRunning {
		return
	}
	line := strings.TrimSpace(m.kvCmdInput)
	if line == "" {
		return
	}
	m.gen++
	m.kvCmdKey = kvCmdKey{conn: conn, cmd: line, gen: m.gen}
	m.kvCmdRunning = true
	m.kvCmdErr = ""
	m.requestRepaint()
}
