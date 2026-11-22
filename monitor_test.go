package main

// monitor_test.go — the monitoring view: the headline metrics come from the
// server's own variables, and a metric the engine does not report is a dash,
// never a zero.

import (
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func monitorVars() []dbcore.ServerVariable {
	return []dbcore.ServerVariable{
		{Name: "Threads_connected", Value: "7"},
		{Name: "max_connections", Value: "151"},
		{Name: "Threads_running", Value: "2"},
		{Name: "Slow_queries", Value: "3"},
		{Name: "Uptime", Value: "86400"},
	}
}

func TestMonitorMetricsPerEngine(t *testing.T) {
	// MySQL has its own counters.
	if len(monitorMetrics("mysql")) == 0 {
		t.Fatal("MySQL has no metrics")
	}
	if len(monitorMetrics("mariadb")) == 0 {
		t.Fatal("MariaDB has no metrics")
	}
	if len(monitorMetrics("postgresql")) == 0 {
		t.Fatal("PostgreSQL has no metrics")
	}
	if len(monitorMetrics("mssql")) == 0 {
		t.Fatal("SQL Server has no metrics")
	}
	// An engine without the concept has none: the panel says so.
	if len(monitorMetrics("sqlite")) != 0 {
		t.Fatal("SQLite claims metrics")
	}
	if monitorSupported("sqlite") {
		t.Fatal("SQLite is reported as monitorable")
	}
	if !monitorSupported("mysql") {
		t.Fatal("MySQL is reported as not monitorable")
	}
}

func TestMonitorMetricValueReadsTheServerNumber(t *testing.T) {
	metrics := monitorMetrics("mysql")
	connected := metrics[0] // 连接数 → Threads_connected
	value, found := monitorMetricValue(connected, monitorVars())
	if !found || value != "7" {
		t.Fatalf("value = %q found = %v", value, found)
	}
	// A metric the server does not report is not found: the caller shows a
	// dash, never a zero.
	for _, metric := range metrics {
		if _, ok := monitorMetricValue(metric, monitorVars()); ok {
			continue
		}
	}
	missing := monitorMetric{Label: "x", Variables: []string{"no_such_variable"}}
	if _, found := monitorMetricValue(missing, monitorVars()); found {
		t.Fatal("a missing variable was reported as found")
	}
}

func TestMonitorMetricValueTakesTheFirstNameThatExists(t *testing.T) {
	// A metric lists its variable names most specific first: the first one
	// the server reports wins.
	metric := monitorMetric{Label: "x", Variables: []string{"new_name", "old_name"}}
	value, found := monitorMetricValue(metric, []dbcore.ServerVariable{
		{Name: "old_name", Value: "5"},
	})
	if !found || value != "5" {
		t.Fatalf("value = %q found = %v", value, found)
	}
	value, found = monitorMetricValue(metric, []dbcore.ServerVariable{
		{Name: "old_name", Value: "5"},
		{Name: "new_name", Value: "9"},
	})
	if !found || value != "9" {
		t.Fatalf("value = %q found = %v", value, found)
	}
}

func TestMonitorMetricValueIgnoresCase(t *testing.T) {
	metric := monitorMetric{Label: "x", Variables: []string{"Threads_Connected"}}
	value, found := monitorMetricValue(metric, monitorVars())
	if !found || value != "7" {
		t.Fatalf("value = %q found = %v", value, found)
	}
}

func TestMonitorVariableListIsSorted(t *testing.T) {
	vars := monitorVariableList([]dbcore.ServerVariable{
		{Name: "zebra", Value: "1"},
		{Name: "Apple", Value: "2"},
		{Name: "mango", Value: "3"},
	})
	if vars[0].Name != "Apple" || vars[1].Name != "mango" || vars[2].Name != "zebra" {
		t.Fatalf("order = %+v", vars)
	}
}

func TestFilterMonitorVariables(t *testing.T) {
	vars := monitorVars()
	// An empty filter keeps everything.
	if len(filterMonitorVariables(vars, "")) != len(vars) {
		t.Fatal("an empty filter dropped variables")
	}
	// The name matches.
	got := filterMonitorVariables(vars, "threads")
	if len(got) != 2 {
		t.Fatalf("filtered = %+v", got)
	}
	// The value matches too.
	got = filterMonitorVariables(vars, "151")
	if len(got) != 1 || got[0].Name != "max_connections" {
		t.Fatalf("filtered = %+v", got)
	}
	// No match yields nothing.
	if len(filterMonitorVariables(vars, "zzz")) != 0 {
		t.Fatal("a missing filter matched")
	}
}

func TestMonitorFilterMatchesTheDescription(t *testing.T) {
	vars := []dbcore.ServerVariable{
		{Name: "max_connections", Value: "151", Desc: "the maximum number of clients"},
	}
	got := filterMonitorVariables(vars, "maximum")
	if len(got) != 1 {
		t.Fatalf("filtered = %+v", got)
	}
}
