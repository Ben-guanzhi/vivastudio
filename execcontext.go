package main

// execcontext.go — execution purpose tagging (Stage 2.1 of
// docs/evolution-plan.md). DBeaver's DBCExecutionPurpose and Beekeeper's
// AppContextProvider both attach "who asked and why" to a database call, so
// internal catalog/monitor/sync work cannot be mistaken for a user query.
//
// VivaStudio's query history is the user's statement log: only purposeUser
// belongs there. Everything else is a real database query with a real purpose,
// never a suppressed failure or an empty result (CLAUDE.md iron rule 2).

import (
	"context"
	"sync"
)

// execPurpose classifies a statement's origin.
type execPurpose string

const (
	purposeUser     execPurpose = "user"     // editor run, explain, bound/parameter run
	purposeCatalog  execPurpose = "catalog"  // schema/catalog load and refresh
	purposeSession  execPurpose = "session"  // sessions/locks monitor
	purposeMonitor  execPurpose = "monitor"  // server variables
	purposeSync     execPurpose = "sync"     // schema/data comparison and sync
	purposeExport   execPurpose = "export"   // export / query-to-file
	purposeImport   execPurpose = "import"   // CSV import row inserts
	purposeBrowse   execPurpose = "browse"   // data-grid page read
	purposePlan     execPurpose = "plan"     // EXPLAIN plan
	purposeSearch   execPurpose = "search"   // cross-object search
	purposeDesign   execPurpose = "design"   // table designer apply
	purposeTx       execPurpose = "tx"       // explicit commit / rollback
	purposeTxProbe  execPurpose = "txprobe"  // transaction-state server read-back probes
	purposeInternal execPurpose = "internal" // connection probes and metadata helpers
)

// purposeLabel names a purpose in the running-query panel. It is a UI string
// key; the caller translates it through tr().
func purposeLabel(p execPurpose) string {
	switch p {
	case purposeUser:
		return "用户查询"
	case purposeCatalog:
		return "目录加载"
	case purposeSession:
		return "会话查看"
	case purposeMonitor:
		return "服务器监控"
	case purposeSync:
		return "数据同步"
	case purposeExport:
		return "数据导出"
	case purposeImport:
		return "数据导入"
	case purposeBrowse:
		return "目录浏览"
	case purposePlan:
		return "执行计划"
	case purposeSearch:
		return "全局搜索"
	case purposeDesign:
		return "表设计器"
	case purposeTx:
		return "事务提交"
	case purposeTxProbe:
		return "事务状态探针"
	default:
		return "内部查询"
	}
}

// statementLog records one user-visible statement at the point its effect is
// armed, before the query runs. The effect key carries the purpose so the
// recording decision travels with the work, not with a model boolean that can
// be left armed by a cancelled or superseded run.
type execContext struct {
	By      string      // "user" or "app"
	Purpose execPurpose // why this statement was issued
}

func userExec() execContext {
	return execContext{By: "user", Purpose: purposeUser}
}

func appExec(p execPurpose) execContext {
	return execContext{By: "app", Purpose: p}
}

// WithExecContext attaches the execution context to a context so db-layer
// helpers (and future diagnostics) can read it without a separate parameter.
func WithExecContext(ctx context.Context, ec execContext) context.Context {
	return context.WithValue(ctx, execContextKey{}, ec)
}

// ExecContextFrom reads the execution context from ctx, defaulting to
// appExec(purposeInternal) when none was attached (defensive: unlabeled
// background work is never counted as a user query).
func ExecContextFrom(ctx context.Context) execContext {
	if ec, ok := ctx.Value(execContextKey{}).(execContext); ok {
		return ec
	}
	return appExec(purposeInternal)
}

type execContextKey struct{}

// execRecorder is the process-wide, append-only log of user statements. It is
// separated from the UI's effect plumbing so the db/effect layers only declare
// a purpose and the recorder decides what enters history.
type execRecorder struct {
	mu      sync.Mutex
	entries []historyEntry
}

func (r *execRecorder) record(ec execContext, e historyEntry) {
	if ec.By != "user" || ec.Purpose != purposeUser {
		return
	}
	r.mu.Lock()
	r.entries = append(r.entries, e)
	r.mu.Unlock()
}

func (r *execRecorder) drain() []historyEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.entries
	r.entries = nil
	return out
}
