package proc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrepareLogRotation(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		if err := os.WriteFile(filepath.Join(dir, "20260101-00000"+string(rune('1'+i))+".log"), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "latest.log"), []byte("old latest"), 0o644); err != nil {
		t.Fatal(err)
	}
	latest, err := PrepareLog(dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if latest != filepath.Join(dir, "latest.log") {
		t.Fatalf("latest = %q", latest)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var logs int
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".log") {
			logs++
		}
	}
	if logs > 2 {
		t.Fatalf("log files = %d, want <= 2", logs)
	}
}

func TestStartTailAndExit(t *testing.T) {
	dir := t.TempDir()
	p, err := Start("/bin/sh", []string{"-c", "printf 'line1\\nline2\\n'; sleep 0.1"}, dir, filepath.Join(dir, "logs"), 3)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case exit := <-p.Done():
		if exit.Err != nil {
			t.Fatalf("exit: %+v", exit)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("process did not exit")
	}
	lines, err := Tail(p.LogPath, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) < 2 || !strings.Contains(strings.Join(lines, "\n"), "line2") {
		t.Fatalf("tail = %#v", lines)
	}
}

func TestStop(t *testing.T) {
	dir := t.TempDir()
	p, err := Start("/bin/sh", []string{"-c", "sleep 10"}, dir, filepath.Join(dir, "logs"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Running() {
		t.Fatal("process should be running")
	}
	if err := p.Stop(time.Second); err != nil {
		t.Fatal(err)
	}
	if p.Running() {
		t.Fatal("process should be stopped")
	}
}

func TestLatestCrashReport(t *testing.T) {
	dir := t.TempDir()
	if got := LatestCrashReport(dir); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
	path := filepath.Join(dir, "hs_err_pid123.log")
	if err := os.WriteFile(path, []byte("crash"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LatestCrashReport(dir); got != path {
		t.Fatalf("got %q, want %q", got, path)
	}
}

func TestDiagnose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "latest.log")
	if err := os.WriteFile(path, []byte("java.lang.OutOfMemoryError: Java heap space\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Diagnose(path, 1); got != "内存不足（OutOfMemoryError）" {
		t.Fatalf("diagnose = %q", got)
	}
	if got := Diagnose(path, 0); got != "已退出（0）" {
		t.Fatalf("diagnose zero = %q", got)
	}
}
