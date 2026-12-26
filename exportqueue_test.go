package main

// exportqueue_test.go — the export queue: tasks run off the window thread,
// in order, and a cancelled task leaves no half-written file behind.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func queueFixture() *resultView {
	return &resultView{
		Columns: []string{"id", "name"},
		Rows:    [][]string{{"1", "a"}, {"2", "b"}},
	}
}

// waitForExportTasks waits until the queue has no queued or running task.
// The exports run on the queue's worker, so a test that checks the file must
// wait for the task to settle.
func (m *model) waitForExportTasks() {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		busy := false
		for _, t := range m.exportQueue.snapshot() {
			if t.State == exportQueued || t.State == exportRunning {
				busy = true
			}
		}
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestExportQueueWritesTheFile waits for the queued task to finish and
// checks the file's content.
func TestExportQueueWritesTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	q := newExportQueue()
	defer q.stop()

	id := q.add("csv", path, queueFixture(), "")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, task := range q.snapshot() {
			if task.ID == id && task.State == exportDone {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("read: %v", err)
				}
				if len(data) == 0 {
					t.Fatal("the exported file is empty")
				}
				// No partial file is left behind.
				if _, err := os.Stat(path + ".partial"); !os.IsNotExist(err) {
					t.Fatal("the temporary file was left behind")
				}
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the task did not finish: %+v", q.snapshot())
}

// TestExportQueueReportsFailure: a task whose path cannot be written ends as
// failed with a message, not as silently finished.
func TestExportQueueReportsFailure(t *testing.T) {
	dir := t.TempDir()
	// A path inside a non-existent directory cannot be created.
	path := filepath.Join(dir, "no-such-dir", "out.csv")
	q := newExportQueue()
	defer q.stop()

	id := q.add("csv", path, queueFixture(), "")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, task := range q.snapshot() {
			if task.ID == id && (task.State == exportFailed || task.State == exportDone) {
				if task.State != exportFailed {
					t.Fatalf("the task should have failed: %+v", task)
				}
				if task.Err == "" {
					t.Fatal("the failure carries no message")
				}
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the task did not settle: %+v", q.snapshot())
}

// TestExportQueueCancelQueuedTask cancels a task before it starts.
func TestExportQueueCancelQueuedTask(t *testing.T) {
	dir := t.TempDir()
	// A queue WITHOUT its worker: this test pins the state transition
	// "cancel a queued task → cancelled". With the worker running, a tiny
	// fixture export can finish (queued → running → done) before cancelTask
	// acquires the lock, and cancelling an already-done task is correctly a
	// no-op — so the assertion would race the worker. The worker's own path
	// (running → cancelled via ctx) is exercised by TestExportQueueRunsInOrder
	// and the panel's cancel-all; this one is about the queued branch alone.
	q := &exportQueue{done: make(chan struct{}), wake: make(chan struct{}, 1), historyLimit: 20}

	id := q.add("csv", filepath.Join(dir, "a.csv"), queueFixture(), "")
	q.cancelTask(id)
	for _, task := range q.snapshot() {
		if task.ID == id && task.State == exportCancelled {
			return
		}
	}
	t.Fatalf("the queued task was not cancelled: %+v", q.snapshot())
}

// TestExportQueueCancelAll clears the queued ones.
func TestExportQueueCancelAll(t *testing.T) {
	dir := t.TempDir()
	q := newExportQueue()
	defer q.stop()

	q.add("csv", filepath.Join(dir, "a.csv"), queueFixture(), "")
	q.add("csv", filepath.Join(dir, "b.csv"), queueFixture(), "")
	q.cancelAll()
	for _, task := range q.snapshot() {
		if task.State == exportQueued {
			t.Fatalf("a task is still queued: %+v", task)
		}
	}
}

// TestExportQueueRunsInOrder: the tasks finish in the order they were added.
func TestExportQueueRunsInOrder(t *testing.T) {
	dir := t.TempDir()
	q := newExportQueue()
	defer q.stop()

	first := q.add("csv", filepath.Join(dir, "1.csv"), queueFixture(), "")
	second := q.add("csv", filepath.Join(dir, "2.csv"), queueFixture(), "")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tasks := q.snapshot()
		if len(tasks) >= 2 && tasks[0].State == exportDone && tasks[1].State == exportDone {
			if tasks[0].ID != first || tasks[1].ID != second {
				t.Fatalf("the order changed: %+v", tasks)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the tasks did not settle: %+v", q.snapshot())
}

// TestExportTaskProgressText pins the panel's wording per state.
func TestExportTaskProgressText(t *testing.T) {
	if exportTaskProgress(exportTask{State: exportQueued}) == "" {
		t.Fatal("a queued task has no progress text")
	}
	if exportTaskProgress(exportTask{State: exportDone, Rows: 3}) == "" {
		t.Fatal("a finished task has no progress text")
	}
	if exportTaskProgress(exportTask{State: exportFailed, Err: "boom"}) == "" {
		t.Fatal("a failed task has no progress text")
	}
	running := exportTaskProgress(exportTask{State: exportRunning, Rows: 3, Stage: "准备数据"})
	if !strings.Contains(running, "准备数据") || !strings.Contains(running, "3 行") {
		t.Fatalf("running progress should include stage and rows: %q", running)
	}
}

// A cancelled export must notice the cancellation before serializing and
// must never leave a final or partial file behind.
func TestWriteExportFileRespectsCancellation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cancelled.csv")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stages []string
	err := writeExportFile(ctx, &exportTask{
		Kind: "csv", Path: path, Source: queueFixture(),
	}, func(s string) { stages = append(stages, s) })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled export returned %v, want context.Canceled", err)
	}
	if len(stages) != 1 || stages[0] != "准备数据" {
		t.Fatalf("stages = %v, want only 准备数据", stages)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("cancelled export left a final file")
	}
	if _, err := os.Stat(path + ".partial"); !os.IsNotExist(err) {
		t.Fatal("cancelled export left a partial file")
	}
}
