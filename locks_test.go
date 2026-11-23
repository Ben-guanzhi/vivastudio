package main

import (
	"strings"
	"testing"
)

// lockEngines lists the engine kinds that support lock monitoring. DM8's
// v$lock was verified on a live 20241022 instance (see dm_live_test.go).
var lockEngines = []string{"postgresql", "mysql", "mssql", "oracle", "dm"}

func TestLockEngineSupported(t *testing.T) {
	for _, kind := range lockEngines {
		if !lockEngineSupported(kind) {
			t.Errorf("lockEngineSupported(%q) = false, want true", kind)
		}
	}
	for _, kind := range []string{"sqlite", "", "unknown"} {
		if lockEngineSupported(kind) {
			t.Errorf("lockEngineSupported(%q) = true, want false", kind)
		}
		if sql, ok := lockListSQL(kind); ok || sql != "" {
			t.Errorf("lockListSQL(%q) = (%q, %v), want (\"\", false)", kind, sql, ok)
		}
		if m := lockColumns(kind); m != (lockColumnMap{ID: -1, User: -1, LockType: -1, Mode: -1, Granted: -1, Target: -1, Query: -1}) {
			t.Errorf("lockColumns(%q) = %+v, want all -1", kind, m)
		}
	}
}

func TestLockListSQL(t *testing.T) {
	wantSub := map[string][]string{
		"postgresql": {"pg_locks", "pg_stat_activity"},
		"mysql":      {"information_schema.innodb_trx"},
		"mssql":      {"sys.dm_exec_requests", "blocking_session_id"},
		"oracle":     {"v$session", "blocking_session"},
		"dm":         {"v$lock", "BLOCKED", "TRX_ID"},
	}
	for _, kind := range lockEngines {
		sql, ok := lockListSQL(kind)
		if !ok || sql == "" {
			t.Fatalf("lockListSQL(%q) = (%q, %v), want non-empty SQL", kind, sql, ok)
		}
		for _, sub := range wantSub[kind] {
			if !strings.Contains(sql, sub) {
				t.Errorf("lockListSQL(%q) is missing %q", kind, sub)
			}
		}
	}
}

// splitSelectColumns extracts the SELECT list of a single-table lock query
// and splits it on top-level commas (commas inside parentheses belong to
// function calls such as COALESCE).
func splitSelectColumns(sql string) []string {
	i := strings.Index(sql, "SELECT ")
	j := strings.Index(sql, " FROM ")
	if i < 0 || j < 0 || j <= i {
		return nil
	}
	list := sql[i+len("SELECT ") : j]
	var cols []string
	depth, start := 0, 0
	for k, r := range list {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				cols = append(cols, strings.TrimSpace(list[start:k]))
				start = k + 1
			}
		}
	}
	return append(cols, strings.TrimSpace(list[start:]))
}

func TestLockColumnsMatchSelect(t *testing.T) {
	wantCount := map[string]int{"postgresql": 7, "mysql": 7, "mssql": 7, "oracle": 7, "dm": 7}
	wantMap := map[string]lockColumnMap{
		"postgresql": {ID: 0, User: 1, LockType: 2, Mode: 3, Granted: 4, Target: 5, Query: 6},
		"mysql":      {ID: 1, User: -1, LockType: 2, Mode: -1, Granted: 0, Target: 5, Query: 6},
		"mssql":      {ID: 0, User: 1, LockType: 2, Mode: 3, Granted: 4, Target: 5, Query: 6},
		"oracle":     {ID: 0, User: 1, LockType: 2, Mode: 3, Granted: 4, Target: 5, Query: 6},
		"dm":         {ID: 0, User: 1, LockType: 2, Mode: 3, Granted: 4, Target: 5, Query: 6},
	}
	for _, kind := range lockEngines {
		sql, ok := lockListSQL(kind)
		if !ok {
			t.Fatalf("lockListSQL(%q) not supported", kind)
		}
		cols := splitSelectColumns(sql)
		if len(cols) != wantCount[kind] {
			t.Fatalf("lockListSQL(%q) has %d columns, want %d: %q", kind, len(cols), wantCount[kind], cols)
		}
		m := lockColumns(kind)
		if m != wantMap[kind] {
			t.Errorf("lockColumns(%q) = %+v, want %+v", kind, m, wantMap[kind])
		}
		for name, idx := range map[string]int{"ID": m.ID, "User": m.User, "LockType": m.LockType, "Mode": m.Mode, "Granted": m.Granted, "Target": m.Target, "Query": m.Query} {
			if idx < -1 || idx >= len(cols) {
				t.Errorf("lockColumns(%q).%s = %d, out of range for %d columns", kind, name, idx, len(cols))
			}
		}
	}
}

func TestMapLockRow(t *testing.T) {
	tests := []struct {
		name string
		kind string
		row  []string
		want lockInfo
	}{
		{
			name: "postgresql granted passthrough",
			kind: "postgresql",
			row:  []string{"4242", "alice", "transactionid", "ExclusiveLock", "no", "accounts", "UPDATE accounts SET balance = balance - 1 WHERE id = 7"},
			want: lockInfo{ID: "4242", User: "alice", LockType: "transactionid", Mode: "ExclusiveLock", Target: "accounts", Granted: "no", Query: "UPDATE accounts SET balance = balance - 1 WHERE id = 7", Kind: "postgresql"},
		},
		{
			name: "mysql numeric granted becomes yes",
			kind: "mysql",
			row:  []string{"987654", "37", "LOCK WAIT", "", "-", "2", "SELECT * FROM orders FOR UPDATE"},
			want: lockInfo{ID: "37", User: "-", LockType: "LOCK WAIT", Mode: "-", Target: "2", Granted: "yes", Query: "SELECT * FROM orders FOR UPDATE", Kind: "mysql"},
		},
		{
			name: "mssql blocked request",
			kind: "mssql",
			row:  []string{"55", "bob", "LCK_M_X", "KEY: 1:720575940", "no", "2300", ""},
			want: lockInfo{ID: "55", User: "bob", LockType: "LCK_M_X", Mode: "KEY: 1:720575940", Target: "2300", Granted: "no", Query: "", Kind: "mssql"},
		},
		{
			name: "oracle blocked session",
			kind: "oracle",
			row:  []string{"19", "SCOTT", "lock", "154 47 3", "no", "-", ""},
			want: lockInfo{ID: "19", User: "SCOTT", LockType: "lock", Mode: "154 47 3", Target: "-", Granted: "no", Query: "", Kind: "oracle"},
		},
		{
			name: "postgresql short row stays safe",
			kind: "postgresql",
			row:  []string{"4242", "alice", "transactionid"},
			want: lockInfo{ID: "4242", User: "alice", LockType: "transactionid", Mode: "-", Target: "-", Granted: "-", Query: "", Kind: "postgresql"},
		},
		{
			// Index 0 (trx_id) is still present, so Granted normalizes to "yes".
			name: "mysql short row keeps granted yes",
			kind: "mysql",
			row:  []string{"987654"},
			want: lockInfo{ID: "-", User: "-", LockType: "-", Mode: "-", Target: "-", Granted: "yes", Query: "", Kind: "mysql"},
		},
		{
			// Empty row: every index is out of range, so everything is "-".
			name: "mysql empty row stays safe",
			kind: "mysql",
			row:  []string{},
			want: lockInfo{ID: "-", User: "-", LockType: "-", Mode: "-", Target: "-", Granted: "-", Query: "", Kind: "mysql"},
		},
		{
			name: "unknown engine maps to placeholders",
			kind: "sqlite",
			row:  []string{"1", "2"},
			want: lockInfo{ID: "-", User: "-", LockType: "-", Mode: "-", Target: "-", Granted: "-", Query: "", Kind: "sqlite"},
		},
	}
	for _, tc := range tests {
		if got := mapLockRow(tc.kind, nil, tc.row); got != tc.want {
			t.Errorf("%s: mapLockRow(%q, ...) = %+v, want %+v", tc.name, tc.kind, got, tc.want)
		}
	}
}

func TestLockKillReusesSessionKill(t *testing.T) {
	ids := map[string]string{"postgresql": "4242", "mysql": "37", "mssql": "55", "oracle": "19"}
	for _, kind := range lockEngines {
		info := lockInfo{ID: ids[kind], Kind: kind}
		sql, ok := killSessionSQL(kind, sessionInfo{ID: info.ID, Kind: kind})
		if !ok || sql == "" {
			t.Errorf("killSessionSQL(%q, sessionInfo{ID: %q}) = (%q, %v), want non-empty SQL", kind, info.ID, sql, ok)
			continue
		}
		if !strings.Contains(sql, info.ID) {
			t.Errorf("killSessionSQL(%q, ...) = %q, does not reference lock ID %q", kind, sql, info.ID)
		}
	}
}
