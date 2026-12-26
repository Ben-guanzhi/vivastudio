package main

// exportqueue.go — the export task queue.
//
// Exporting a hundred thousand rows serializes them into a string, and
// doing that on the window thread freezes the UI for the duration. The
// queue runs the exports on a worker instead: the window keeps painting, the
// task shows its progress, and a long export can be cancelled.
//
// The queue is deliberately small. It runs one task at a time (a second
// export would compete for the same disk and the same memory), it keeps a
// bounded number of finished tasks (the panel would otherwise grow without
// end), and a cancelled task leaves no half-written file behind — a partial
// CSV that looks complete is worse than no file.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// removeFileQuietly deletes a file, ignoring the failure: it is cleanup on a
// path that is already going away.
func removeFileQuietly(path string) error {
	if path == "" {
		return nil
	}
	return os.Remove(path)
}

// exportTaskState is a task's state.
type exportTaskState string

const (
	exportQueued    exportTaskState = "queued"
	exportRunning   exportTaskState = "running"
	exportDone      exportTaskState = "done"
	exportFailed    exportTaskState = "failed"
	exportCancelled exportTaskState = "cancelled"
)

// exportTask is one queued export.
type exportTask struct {
	ID   int
	Kind string // csv | json | sql | md | html | xml | xlsx
	Path string
	// Source is the result view to serialize. It is captured when the task is
	// queued, so a later query in the grid does not change what is written.
	Source *resultView
	// Table names the browsed table (the SQL format needs it).
	Table string

	State exportTaskState
	Stage string // current phase while running ("准备数据" / "写入文件")
	Rows  int
	Bytes int64
	Err   string
	// Started/Finished are for the panel's timing line.
	Started  time.Time
	Finished time.Time
}

// exportQueue runs the queued exports.
type exportQueue struct {
	mu    sync.Mutex
	tasks []*exportTask
	next  int
	// cancel stops the running task.
	cancel context.CancelFunc
	// done is closed when the worker stops.
	done chan struct{}
	// wake asks the worker to look for work.
	wake chan struct{}
	// historyLimit is how many finished tasks are kept.
	historyLimit int
	// stopped marks the queue as shut down; the worker sees it and exits.
	stopped bool
	// onChange wakes the window when a task changes state, so the panel
	// repaints while it is open. Nil in tests that construct a queue directly.
	onChange func()
}

// notify wakes the window after a state change; safe to call with no callback.
func (q *exportQueue) notify() {
	if q.onChange != nil {
		q.onChange()
	}
}

// newExportQueue makes a queue with its worker running.
func newExportQueue() *exportQueue {
	q := &exportQueue{
		done:         make(chan struct{}),
		wake:         make(chan struct{}, 1),
		historyLimit: 20,
	}
	go q.run()
	return q
}

// add queues a task and returns its id.
func (q *exportQueue) add(kind, path string, src *resultView, table string) int {
	q.mu.Lock()
	q.next++
	t := &exportTask{
		ID:     q.next,
		Kind:   kind,
		Path:   path,
		Source: src,
		Table:  table,
		State:  exportQueued,
	}
	q.tasks = append(q.tasks, t)
	q.mu.Unlock()
	q.signal()
	q.notify()
	return t.ID
}

// signal nudges the worker.
func (q *exportQueue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// snapshot returns a copy of the task list for the panel. The tasks
// themselves are shared: the panel reads their fields, and the worker
// updates them under the queue's lock.
func (q *exportQueue) snapshot() []exportTask {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]exportTask, 0, len(q.tasks))
	for _, t := range q.tasks {
		out = append(out, *t)
	}
	return out
}

// cancelAll stops the running task and clears the queued ones.
func (q *exportQueue) cancelAll() {
	q.mu.Lock()
	for _, t := range q.tasks {
		if t.State == exportQueued {
			t.State = exportCancelled
		}
	}
	cancel := q.cancel
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// cancelTask stops one task: the running one, or a queued one.
func (q *exportQueue) cancelTask(id int) {
	q.mu.Lock()
	var cancel context.CancelFunc
	for _, t := range q.tasks {
		if t.ID == id {
			switch t.State {
			case exportQueued:
				t.State = exportCancelled
			case exportRunning:
				cancel = q.cancel
			}
		}
	}
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// run is the worker: it takes the first queued task and exports it.
func (q *exportQueue) run() {
	defer close(q.done)
	for {
		q.mu.Lock()
		var task *exportTask
		for _, t := range q.tasks {
			if t.State == exportQueued {
				task = t
				break
			}
		}
		q.mu.Unlock()
		if task == nil {
			q.mu.Lock()
			stopped := q.stopped
			q.mu.Unlock()
			if stopped {
				return
			}
			select {
			case <-q.wake:
				continue
			case <-q.done:
				return
			}
		}
		q.execute(task)
	}
}

// execute writes one task's file.
func (q *exportQueue) execute(task *exportTask) {
	ctx, cancel := context.WithCancel(context.Background())
	q.mu.Lock()
	q.cancel = cancel
	task.State = exportRunning
	task.Started = time.Now()
	q.mu.Unlock()
	defer cancel()

	// Stage updates travel through the queue mutex so the panel snapshot
	// never races with the worker's progress writes.
	setStage := func(stage string) {
		q.mu.Lock()
		task.Stage = stage
		q.mu.Unlock()
		q.notify()
	}
	err := writeExportFile(ctx, task, setStage)
	q.mu.Lock()
	task.Stage = ""
	task.Finished = time.Now()
	q.cancel = nil
	switch {
	case err == nil:
		task.State = exportDone
	case ctx.Err() != nil:
		task.State = exportCancelled
		// A cancelled export must not leave a partial file that looks
		// complete.
		_ = removeFileQuietly(task.Path)
	default:
		task.State = exportFailed
		task.Err = err.Error()
	}
	q.trimHistoryLocked()
	q.mu.Unlock()
	q.signal()
	q.notify()
}

// trimHistoryLocked drops the oldest finished tasks beyond the limit.
func (q *exportQueue) trimHistoryLocked() {
	finished := 0
	for _, t := range q.tasks {
		switch t.State {
		case exportDone, exportFailed, exportCancelled:
			finished++
		}
	}
	for finished > q.historyLimit {
		// The oldest finished task goes first.
		for i, t := range q.tasks {
			switch t.State {
			case exportDone, exportFailed, exportCancelled:
				q.tasks = append(q.tasks[:i], q.tasks[i+1:]...)
				finished--
				goto trimmed
			}
		}
	}
trimmed:
}

// stop shuts the worker down. The worker owns the done channel and closes it
// exactly once; stop only asks it to stop, so calling stop twice (or racing
// the worker's own exit) cannot panic on a double close.
func (q *exportQueue) stop() {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return
	}
	q.stopped = true
	cancel := q.cancel
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	q.signal()
}

// writeExportFile serializes the task's source and writes it. The write goes
// through a temporary file that is renamed into place, so a cancelled export
// never leaves a half-written file under the final name.
func writeExportFile(ctx context.Context, task *exportTask, onStage func(string)) error {
	if onStage != nil {
		onStage("准备数据")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := serializeExport(task.Kind, task.Source, task.Table)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if onStage != nil {
		onStage("写入文件")
	}
	tmp := task.Path + ".partial"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if ctx.Err() != nil {
		_ = removeFileQuietly(tmp)
		return ctx.Err()
	}
	if err := os.Rename(tmp, task.Path); err != nil {
		_ = removeFileQuietly(tmp)
		return err
	}
	return nil
}

// serializeExport renders a result view in the requested format.
func serializeExport(kind string, src *resultView, table string) ([]byte, error) {
	switch kind {
	case "json":
		return jsonOf(src), nil
	case "sql":
		return sqlOf(src, table), nil
	case "md":
		return markdownOf(src), nil
	case "html":
		return htmlOf(src), nil
	case "xml":
		return xmlOf(src), nil
	case "xlsx":
		return xlsxOf(src)
	default:
		return csvOf(src), nil
	}
}

// exportTaskLabel names a task for the panel: the format and the file.
func exportTaskLabel(t exportTask) string {
	return strings.ToUpper(t.Kind) + " · " + t.Path
}

// exportTaskProgress renders the task's progress line.
func exportTaskProgress(t exportTask) string {
	switch t.State {
	case exportQueued:
		return tr("排队中")
	case exportRunning:
		base := fmt.Sprintf(tr("导出中（%d 行）"), t.Rows)
		if t.Stage != "" {
			return base + " · " + tr(t.Stage)
		}
		return base
	case exportDone:
		return fmt.Sprintf(tr("完成（%d 行）"), t.Rows)
	case exportFailed:
		return tr("失败：") + t.Err
	case exportCancelled:
		return tr("已取消")
	}
	return ""
}
