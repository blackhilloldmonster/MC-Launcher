package wails

import (
	"context"
	"testing"
	"time"
)

func TestTaskManagerDoneAndCancel(t *testing.T) {
	m := NewTaskManager()
	finished := make(chan string, 4)
	m.emit = func(name string, _ any) {
		switch name {
		case "task:done", "task:failed":
			finished <- name
		}
	}

	m.Start("prepare", "inst-1", func(_ context.Context, report func(TaskProgress)) error {
		report(TaskProgress{Stage: "下载", Done: 1, Total: 2})
		report(TaskProgress{Stage: "完成", Done: 2, Total: 2})
		return nil
	})
	select {
	case name := <-finished:
		if name != "task:done" {
			t.Fatalf("event = %q, want task:done", name)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("task did not finish")
	}

	started := make(chan struct{})
	id := m.Start("prepare", "inst-2", func(ctx context.Context, _ func(TaskProgress)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("task did not start")
	}
	if err := m.Cancel(id); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	select {
	case name := <-finished:
		if name != "task:failed" {
			t.Fatalf("event = %q, want task:failed", name)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled task did not report failure")
	}
}
