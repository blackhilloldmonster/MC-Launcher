package wails

import (
	"context"
	"fmt"
	"testing"
	"time"

	"mc-launcher/internal/download"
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

func TestSourceForHost(t *testing.T) {
	cases := map[string]string{
		"bmclapi2.bangbang93.com":     "china",
		"mirror.tuna.tsinghua.edu.cn": "china",
		"mirrors.ustc.edu.cn":         "china",
		"piston-meta.mojang.com":      "official",
		"libraries.minecraft.net":     "official",
		"github.com":                  "official",
		"example.com":                 "",
	}
	for host, want := range cases {
		if got := sourceForHost(host); got != want {
			t.Errorf("sourceForHost(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestTaskManagerFailureDetails(t *testing.T) {
	m := NewTaskManager()
	results := make(chan TaskResult, 1)
	m.emit = func(name string, data any) {
		if name == "task:failed" {
			results <- data.(TaskResult)
		}
	}
	m.Start("prepare", "inst-1", func(_ context.Context, _ func(TaskProgress)) error {
		return fmt.Errorf("download: %w", &download.DownloadError{
			Kind: download.KindHTTP403, URL: "https://bmclapi2.bangbang93.com/a.jar", Attempt: 2,
		})
	})
	select {
	case result := <-results:
		if result.Source != "china" || result.Host != "bmclapi2.bangbang93.com" || result.Attempt != 2 || result.ErrorKind != "http_403" || result.URL == "" {
			t.Fatalf("failure details = %+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("task failed event missing")
	}
}
