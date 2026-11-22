package main

// runpanel_test.go — the running-query panel: the panel says what is
// running, for how long, and that a stop was asked for.

import (
	"strings"
	"testing"
	"time"
)

func TestFormatElapsed(t *testing.T) {
	// Under a minute: seconds.
	if got := formatElapsed(1500 * time.Millisecond); got != "1.5s" {
		t.Fatalf("elapsed = %q", got)
	}
	// Over a minute: minutes and seconds.
	if got := formatElapsed(95 * time.Second); got != "1m35s" {
		t.Fatalf("elapsed = %q", got)
	}
	// A negative duration (a clock that went back) reads as zero.
	if got := formatElapsed(-time.Second); got != "0.0s" {
		t.Fatalf("elapsed = %q", got)
	}
}

func TestOneLineSQL(t *testing.T) {
	// A multi-line statement collapses to one line.
	got := oneLineSQL("SELECT id\nFROM users\nWHERE id = 1")
	if strings.Contains(got, "\n") {
		t.Fatalf("sql = %q", got)
	}
	if got != "SELECT id FROM users WHERE id = 1" {
		t.Fatalf("sql = %q", got)
	}
	// A long statement is cut, with a mark that says it was.
	long := "SELECT " + strings.Repeat("x", 300)
	got = oneLineSQL(long)
	if len([]rune(got)) > 121 {
		t.Fatalf("sql is %d runes long", len([]rune(got)))
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("sql = %q", got)
	}
}

func TestRunPanelRecordsTheStatement(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "db1", Kind: builtInKind}}
	m.beginRun(conn, "SELECT 1")
	if m.runSQL != "SELECT 1" {
		t.Fatalf("sql = %q", m.runSQL)
	}
	if m.runConn != "db1" {
		t.Fatalf("conn = %q", m.runConn)
	}
	if m.runStarted.IsZero() {
		t.Fatal("the start time was not recorded")
	}
	// The elapsed time counts from the start; it is never negative.
	if m.runElapsed() < 0 {
		t.Fatalf("the elapsed time is %v", m.runElapsed())
	}
	// A moment later it has grown.
	time.Sleep(2 * time.Millisecond)
	if m.runElapsed() <= 0 {
		t.Fatal("the elapsed time did not grow")
	}
	// The panel is empty once the run lands.
	m.endRun()
	if m.runSQL != "" || !m.runStarted.IsZero() {
		t.Fatalf("the run was not cleared: %+v", m)
	}
}

func TestCancelMarksTheRunAsCancelling(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "db1", Kind: builtInKind}}
	conn.resetScope()
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	m.beginRun(conn, "SELECT pg_sleep(60)")
	m.running = true

	m.cancelQuery()
	// The panel says the statement is being cancelled: the server may take
	// a moment, and pretending it stopped would be a lie.
	if !m.runCancelled {
		t.Fatal("the run was not marked as cancelling")
	}
}
