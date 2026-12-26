package main

// taskprogress.go — progress counters for the background effect tasks shown
// in the unified task panel (import, sync, transfer, multi-table export).
//
// The workers run off the window thread and cannot touch the model; the
// progress object is the one shared cell they update, guarded by its own
// mutex, and the panel snapshots it on the paint thread. The onUpdate callback
// (the model's requestRepaint) is invoked without holding the lock so a wake
// handler can never deadlock against a worker.

import (
	"context"
	"sync"
)

// taskProgress is one running task's progress: done rows (or tables) out of a
// total that may be unknown until the work is planned (total == 0 = unknown).
type taskProgress struct {
	mu       sync.Mutex
	done     int
	total    int
	onUpdate func()
}

// reset clears the counters and installs the repaint callback for a new run.
func (p *taskProgress) reset(onUpdate func()) {
	p.mu.Lock()
	p.done = 0
	p.total = 0
	p.onUpdate = onUpdate
	p.mu.Unlock()
}

// snapshot returns the current counters for the paint thread.
func (p *taskProgress) snapshot() (done, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done, p.total
}

// setTotal records how many rows/tables the run will process (0 = unknown).
func (p *taskProgress) setTotal(n int) {
	p.mu.Lock()
	p.total = n
	notify := p.onUpdate
	p.mu.Unlock()
	if notify != nil {
		notify()
	}
}

// add advances the counter and wakes the window so the panel repaints.
func (p *taskProgress) add(n int) {
	p.mu.Lock()
	p.done += n
	notify := p.onUpdate
	p.mu.Unlock()
	if notify != nil {
		notify()
	}
}

// progressKey carries a *taskProgress through the worker's context so the
// shared transfer/insert/sync helpers can report progress without changing
// their signatures (and without each call site threading a callback).
type progressKey struct{}

func withTaskProgress(ctx context.Context, p *taskProgress) context.Context {
	if p == nil {
		return ctx
	}
	return context.WithValue(ctx, progressKey{}, p)
}

func taskProgressFrom(ctx context.Context) *taskProgress {
	if ctx == nil {
		return nil
	}
	p, _ := ctx.Value(progressKey{}).(*taskProgress)
	return p
}

func addProgress(ctx context.Context, n int) {
	if p := taskProgressFrom(ctx); p != nil {
		p.add(n)
	}
}

func setProgressTotal(ctx context.Context, n int) {
	if p := taskProgressFrom(ctx); p != nil {
		p.setTotal(n)
	}
}
