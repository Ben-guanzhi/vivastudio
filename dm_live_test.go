package main

// dm_live_test.go — DM8 capabilities verified against a real instance.
// Skipped unless VIVASTUDIO_PLUGIN_DM points at the plugin binary.
// Start the WSL container with: wsl docker start dm8
// Run with: VIVASTUDIO_PLUGIN_DM='<plugin.exe>;dm' go test -run TestDMLive -v

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore/sqltext"
)

func openDMLive(t *testing.T) *dbConn {
	t.Helper()
	if os.Getenv("VIVASTUDIO_PLUGIN_DM") == "" {
		t.Skip("set VIVASTUDIO_PLUGIN_DM to run the DM8 live tests")
	}
	plugins.loadWith(nil)
	profile := connProfile{
		Name: "dm-live", Kind: "dm", Host: "localhost", Port: 5236,
		User: "SYSDBA", Database: "SYSDBA",
	}
	conn, err := openConnection(context.Background(), profile, "SYSDBA001", "", "")
	if err != nil {
		t.Fatalf("open DM8: %v", err)
	}
	t.Cleanup(conn.Close)
	return conn
}

// TestDMLiveChecks reads a real CHECK constraint through the plugin's
// viva.checks channel, the same path the navigator uses.
func TestDMLiveChecks(t *testing.T) {
	conn := openDMLive(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// The seed table from the live probe carries CK_AGE (AGE > 0).
	checks, err := conn.listCheckConstraints(ctx, "SYSDBA", "VIVA_PROBE")
	if err != nil {
		t.Fatalf("checks: %v", err)
	}
	if len(checks) == 0 {
		t.Fatal("no CHECK constraint came back from the live DM8")
	}
	var found bool
	for _, c := range checks {
		if strings.Contains(strings.ToUpper(c.Name), "CK_AGE") {
			found = true
		}
	}
	if !found {
		t.Fatalf("CK_AGE missing from %+v", checks)
	}
}

// TestDMLivePartitions reads the partition catalog through the plugin; a
// non-partitioned table returns an empty list without an error.
func TestDMLivePartitions(t *testing.T) {
	conn := openDMLive(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	parts, err := conn.listPartitions(ctx, "SYSDBA", "VIVA_PROBE")
	if err != nil {
		t.Fatalf("partitions: %v", err)
	}
	// The view must be readable; an empty result on a non-partitioned table
	// is correct, an error is not.
	if parts == nil {
		t.Fatal("a readable catalog returned nil rather than an empty list")
	}
}

// TestDMLiveSessions reads the session list from DM8's v$sessions view.
func TestDMLiveSessions(t *testing.T) {
	conn := openDMLive(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sql, ok := sessionListSQL("dm")
	if !ok || !strings.Contains(sql, "v$sessions") {
		t.Fatalf("DM session SQL is wrong: %q", sql)
	}
	view, err := conn.execOne(ctx, sql)
	if err != nil {
		t.Fatalf("sessions: %v", err)
	}
	if len(view.Rows) == 0 {
		t.Fatal("the live DM8 has no sessions at all")
	}
	m := sessionColumns("dm")
	if m.ID != 0 || m.User < 0 {
		t.Fatalf("DM session column map is wrong: %+v", m)
	}
	info := mapSessionRow("dm", view.Columns, view.Rows[0])
	if info.ID == "" || info.ID == "-" {
		t.Fatalf("no session id in %+v", info)
	}
}

// TestDMLiveLocks reads the lock view; the catalog call itself must succeed.
func TestDMLiveLocks(t *testing.T) {
	conn := openDMLive(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sql, ok := lockListSQL("dm")
	if !ok || !strings.Contains(sql, "v$lock") {
		t.Fatalf("DM lock SQL is wrong: %q", sql)
	}
	if _, err := conn.execOne(ctx, sql); err != nil {
		t.Fatalf("locks: %v", err)
	}
}

// TestDMLiveKillSyntax checks the DM session-kill statement is the verified
// SP_CLOSE_SESSION form, not Oracle's ALTER SYSTEM KILL SESSION.
func TestDMLiveKillSyntax(t *testing.T) {
	sql, ok := killSessionSQL("dm", sessionInfo{ID: "12345"})
	if !ok || sql != "CALL SP_CLOSE_SESSION(12345)" {
		t.Fatalf("DM kill SQL = %q, ok=%v", sql, ok)
	}
}

// TestDMLiveMonitor reads the server variables through the plugin's
// viva.servervars channel and checks the headline metrics resolve.
func TestDMLiveMonitor(t *testing.T) {
	conn := openDMLive(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if !monitorSupported("dm") {
		t.Fatal("DM8 reports no monitor metrics after the live verification")
	}
	vars, err := conn.serverVariables(ctx)
	if err != nil {
		t.Fatalf("server variables: %v", err)
	}
	if len(vars) < 100 {
		t.Fatalf("only %d variables came back; expected DM's sysstat + parameter catalogs", len(vars))
	}
	var resolved int
	for _, metric := range monitorMetrics("dm") {
		if _, ok := monitorMetricValue(metric, vars); ok {
			resolved++
		}
	}
	if resolved == 0 {
		t.Fatal("none of the DM headline metrics matched the server's variables")
	}
}

// TestDMPartitionBrowseSQL pins the verified DM partition clause: the same
// SELECT ... PARTITION (p) form MySQL uses, proved on a live 20241022 table.
func TestDMPartitionBrowseSQL(t *testing.T) {
	plan := planPartitionBrowse("SYSDBA", "VIVA_PART", "p1", "", "dm")
	if plan.Kind != partitionBrowseClause {
		t.Fatalf("DM partition plan = %v, want the PARTITION clause", plan.Kind)
	}
	sql := partitionBrowseSQL(plan, "dm")
	if !strings.Contains(sql, "PARTITION (p1)") || strings.Contains(sql, `PARTITION ("p1")`) {
		t.Fatalf("DM partition read SQL = %q (DM rejects a quoted partition name)", sql)
	}
}

// TestDMLiveGrants reads one table's privileges through ALL_TAB_PRIVS and
// the user catalog through ALL_USERS, the two halves of the 授权 tab.
func TestDMLiveGrants(t *testing.T) {
	conn := openDMLive(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	grants, err := conn.listGrants(ctx, "SYSDBA", "VIVA_PROBE")
	if err != nil {
		t.Fatalf("grants: %v", err)
	}
	// A fresh table carries no explicit rows (its owner's access is
	// implicit and does not appear in ALL_TAB_PRIVS), so grant one first:
	// this both seeds the assertion and proves the GRANT spelling.
	if _, err := conn.execOne(ctx, "GRANT SELECT ON SYSDBA.VIVA_PROBE TO PUBLIC"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	grants, err = conn.listGrants(ctx, "SYSDBA", "VIVA_PROBE")
	if err != nil {
		t.Fatalf("grants after grant: %v", err)
	}
	if len(grants) == 0 {
		t.Fatal("the granted row did not come back from ALL_TAB_PRIVS")
	}
	var sawPublicSelect bool
	for _, g := range grants {
		if strings.EqualFold(g.Grantee, "PUBLIC") && strings.EqualFold(g.Privilege, "SELECT") {
			sawPublicSelect = true
		}
	}
	if !sawPublicSelect {
		t.Fatalf("PUBLIC SELECT missing from %d rows: %+v", len(grants), grants)
	}
	for _, g := range grants {
		if g.Grantee == "" || g.Grantee == "-" {
			t.Fatalf("a privilege row without a grantee: %+v", g)
		}
		if normalizeGrantable(g.Grantable) != "YES" && normalizeGrantable(g.Grantable) != "NO" {
			t.Fatalf("grantable %q is not normalized", g.Grantable)
		}
	}
	users, err := conn.listUsers(ctx)
	if err != nil {
		t.Fatalf("users: %v", err)
	}
	var sawSysdba bool
	for _, u := range users {
		if strings.EqualFold(u.Name, "SYSDBA") {
			sawSysdba = true
		}
	}
	if !sawSysdba {
		t.Fatalf("SYSDBA missing from %d users", len(users))
	}
}

// TestDMPlanIsNotStructuredIsDocumented pins the real-server finding that
// DM8 has no statement-shaped plan: the kernel must say so rather than
// inventing a recipe. Verified live on dm8 20241022 (2026-11): EXPLAIN PLAN
// FOR is a syntax error (-2007), EXPLAIN <stmt> is "non-query SQL" (9005),
// and V$SQL_PLAN is a one-row-per-SQL summary with no operator tree.
func TestDMPlanIsNotStructuredIsDocumented(t *testing.T) {
	_, format, ok, err := sqltext.ExplainPlanStructured("dm", "SELECT * FROM t")
	if err != nil {
		t.Fatalf("structured plan for DM should report unsupported via ok=false, got err: %v", err)
	}
	if ok || format != "" {
		t.Fatalf("DM must not claim a structured plan: ok=%v format=%q", ok, format)
	}
	_, err = sqltext.ExplainQuery("dm", "SELECT * FROM t")
	if err == nil || !strings.Contains(err.Error(), "V$SQL_PLAN") {
		t.Fatalf("DM text plan should explain the server-side limitation: %v", err)
	}
}

// TestDMLiveIsolation pins the real-server finding: DM8 accepts the standard
// SET TRANSACTION ISOLATION LEVEL statement.
func TestDMLiveIsolation(t *testing.T) {
	conn := openDMLive(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if sql := isolationSetSQL("read_committed", "dm"); sql == "" {
		t.Fatal("DM8 has no isolation statement after the live verification")
	} else if _, err := conn.execOne(ctx, sql); err != nil {
		t.Fatalf("DM8 rejected %q: %v", sql, err)
	}
}
