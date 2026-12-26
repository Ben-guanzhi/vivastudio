package main

// monitor.go — the monitoring panel: the server's own counters.
//
// The numbers come from the engine, not from guesses: the kernel's
// ServerVariablesReader lists the server's variables (MySQL's SHOW
// VARIABLES, PostgreSQL's pg_settings, SQL Server's sys.configurations) and
// the session list counts the live connections. This file decides which of
// those variables are worth showing first, per engine — the rest stay
// reachable through the filter.

import (
	"sort"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// monitorMetric is one headline number: the variable it reads and what to
// call it.
type monitorMetric struct {
	// Label is what the panel shows.
	Label string
	// Variables are the server variable names that may carry the number,
	// most specific first. The first one the server reports wins, so a
	// renamed variable does not blank the panel.
	Variables []string
}

// monitorMetrics are the headline metrics per engine. The names are the
// engines' own: MySQL's status variables, PostgreSQL's settings, SQL
// Server's configurations.
func monitorMetrics(kind string) []monitorMetric {
	switch kind {
	case "mysql", "mariadb":
		return []monitorMetric{
			{Label: "连接数", Variables: []string{"Threads_connected"}},
			{Label: "最大连接数", Variables: []string{"max_connections"}},
			{Label: "运行中查询", Variables: []string{"Threads_running"}},
			{Label: "缓存命中率", Variables: []string{"Innodb_buffer_pool_hit_rate", "Key_buffer_blocks_hit"}},
			{Label: "慢查询数", Variables: []string{"Slow_queries"}},
			{Label: "平均查询时间(ms)", Variables: []string{"Average_query_time"}},
			{Label: "已用内存(MB)", Variables: []string{"Innodb_buffer_pool_size"}},
			{Label: "服务器运行时间(秒)", Variables: []string{"Uptime"}},
		}
	case "postgresql", "postgres":
		return []monitorMetric{
			{Label: "当前连接数", Variables: []string{"numbackends", "superuser_reserved_connections"}},
			{Label: "最大连接数", Variables: []string{"max_connections"}},
			{Label: "活动连接数", Variables: []string{"active_connections", "sessions_active"}},
			{Label: "空闲连接数", Variables: []string{"idle_connections", "sessions_idle"}},
			{Label: "等待锁的查询", Variables: []string{"waiting_locks", "locks_waiting"}},
			{Label: "缓存命中率", Variables: []string{"cache_hit_ratio", "blks_hit"}},
			{Label: "数据库大小(MB)", Variables: []string{"database_size"}},
			{Label: "已提交事务", Variables: []string{"xact_commit"}},
			{Label: "已回滚事务", Variables: []string{"xact_rollback"}},
		}
	case "mssql":
		return []monitorMetric{
			{Label: "用户连接数", Variables: []string{"user_connections"}},
			{Label: "活动连接数", Variables: []string{"active_connections"}},
			{Label: "最大连接数", Variables: []string{"max_connections"}},
			{Label: "等待的请求", Variables: []string{"waiting_requests"}},
			{Label: "阻塞的请求", Variables: []string{"blocked_requests"}},
			{Label: "缓存命中", Variables: []string{"buffer_cache_hit_ratio", "Buffer Cache Hit Ratio"}},
			{Label: "已提交事务", Variables: []string{"user_transactions"}},
		}
	case "dm":
		// Names are DM8's v$sysstat NAME values, verified on a live 20241022
		// instance. A metric the server does not report shows a dash.
		return []monitorMetric{
			{Label: "会话分配数", Variables: []string{"session alloc count"}},
			{Label: "会话释放数", Variables: []string{"session free count"}},
			{Label: "已提交事务", Variables: []string{"transaction commit count"}},
			{Label: "已回滚事务", Variables: []string{"transaction rollback count"}},
			{Label: "事务总数", Variables: []string{"transaction total count"}},
			{Label: "死锁数", Variables: []string{"transaction deadlock count"}},
			{Label: "锁等待数", Variables: []string{"transaction lock waits"}},
			{Label: "事务总时长(秒)", Variables: []string{"transaction total time in sec"}},
		}
	default:
		return nil
	}
}

// monitorMetricValue finds the first of a metric's variables the server
// reports and returns its value. The second result says whether the metric
// was found at all: a metric the engine does not report is shown as a dash,
// never as a zero.
func monitorMetricValue(metric monitorMetric, vars []dbcore.ServerVariable) (string, bool) {
	lower := make(map[string]string, len(vars))
	for _, v := range vars {
		lower[strings.ToLower(v.Name)] = v.Value
	}
	for _, name := range metric.Variables {
		if value, ok := lower[strings.ToLower(name)]; ok {
			return value, true
		}
	}
	return "", false
}

// monitorVariableList is the full list for the panel's table: the server's
// variables, sorted by name (the kernel's own order is engine-defined).
func monitorVariableList(vars []dbcore.ServerVariable) []dbcore.ServerVariable {
	out := make([]dbcore.ServerVariable, len(vars))
	copy(out, vars)
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// filterMonitorVariables keeps the variables whose name or value contains
// the query (case-insensitively).
func filterMonitorVariables(vars []dbcore.ServerVariable, query string) []dbcore.ServerVariable {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return vars
	}
	var out []dbcore.ServerVariable
	for _, v := range vars {
		if strings.Contains(strings.ToLower(v.Name), q) ||
			strings.Contains(strings.ToLower(v.Value), q) ||
			strings.Contains(strings.ToLower(v.Desc), q) {
			out = append(out, v)
		}
	}
	return out
}

// monitorSupported reports whether the engine can report variables at all.
// The answer comes from the declarative capability table; monitorMetrics
// remains the per-engine headline metric recipe.
func monitorSupported(kind string) bool {
	return engineSupports(kind, capMonitor)
}
