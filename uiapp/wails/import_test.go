package wails

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mc-launcher/internal/instance"
	"mc-launcher/internal/offline"
)

func writeImportFixture(t *testing.T, source string) {
	t.Helper()
	jar := []byte("alpha")
	sum := sha1.Sum(jar)
	versionJSON := []byte(`{"id":"test","mainClass":"net.minecraft.client.main.Main","downloads":{"client":{"url":"https://example.invalid/test.jar","sha1":"` + hex.EncodeToString(sum[:]) + `","size":5}}}`)
	dir := filepath.Join(source, "versions", "test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.json"), versionJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.jar"), jar, 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitTask(t *testing.T, events <-chan TaskResult) TaskResult {
	t.Helper()
	select {
	case result := <-events:
		if !result.OK {
			t.Fatalf("task failed: %s", result.Message)
		}
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("task did not finish")
		return TaskResult{}
	}
}

func TestScanPreflightAndImportTask(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	writeImportFixture(t, source)
	svc := NewLauncherService(nil)
	svc.stagingRoot = staging
	events := make(chan TaskResult, 8)
	svc.tasks.emit = func(name string, data any) {
		if name == "task:done" || name == "task:failed" {
			events <- data.(TaskResult)
		}
	}

	if _, err := svc.ScanLocalResources(ScanInput{SourcePath: source, TargetRoot: target, Versions: []string{"test"}}); err != nil {
		t.Fatal(err)
	}
	scanResult := waitTask(t, events)
	scan, ok := scanResult.Data.(LocalScanSummary)
	if !ok || scan.Counts.Copy != 2 {
		t.Fatalf("scan data = %#v", scanResult.Data)
	}
	pre, err := svc.ImportPreflight(scan.ScanID)
	if err != nil {
		t.Fatal(err)
	}
	if !pre.Writable || pre.Blocking != "" || pre.RequiredBytes <= scan.RequiredBytes {
		t.Fatalf("preflight = %+v", pre)
	}

	if _, err := svc.StartLocalImport(scan.ScanID, ImportPolicy{}); err != nil {
		t.Fatal(err)
	}
	importResult := waitTask(t, events)
	report, ok := importResult.Data.(*offline.ImportReport)
	if !ok || report.Copied != 2 || report.Replaced != 0 {
		t.Fatalf("import data = %#v", importResult.Data)
	}
	if data, err := os.ReadFile(filepath.Join(target, "versions/test/test.jar")); err != nil || string(data) != "alpha" {
		t.Fatalf("target jar = %q, %v", data, err)
	}
}

func TestPreflightBlocksOnDisk(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	writeImportFixture(t, source)
	svc := NewLauncherService(nil)
	svc.stagingRoot = staging
	events := make(chan TaskResult, 2)
	svc.tasks.emit = func(name string, data any) {
		if name == "task:done" || name == "task:failed" {
			events <- data.(TaskResult)
		}
	}
	if _, err := svc.ScanLocalResources(ScanInput{SourcePath: source, TargetRoot: target, Versions: []string{"test"}}); err != nil {
		t.Fatal(err)
	}
	result := waitTask(t, events)
	summary := result.Data.(LocalScanSummary)
	stored, err := svc.lookupScan(summary.ScanID)
	if err != nil {
		t.Fatal(err)
	}
	stored.RequiredBytes = 1 << 60 // force a disk block regardless of host capacity
	pre, err := svc.ImportPreflight(summary.ScanID)
	if err != nil {
		t.Fatal(err)
	}
	if pre.Blocking != "disk" || pre.Sufficient {
		t.Fatalf("preflight = %+v", pre)
	}
	if _, err := svc.StartLocalImport(summary.ScanID, ImportPolicy{}); err == nil {
		t.Fatal("import should be blocked")
	}
}

func TestLookupScanExpires(t *testing.T) {
	svc := NewLauncherService(nil)
	scan := &offline.ScanResult{ScanID: "imp-test"}
	svc.scans[scan.ScanID] = scanEntry{scan: scan, created: time.Now().Add(-scanTTL - time.Minute)}
	if _, err := svc.lookupScan(scan.ScanID); err == nil {
		t.Fatal("expired scan should be rejected")
	}
}

func TestCleanVersions(t *testing.T) {
	if _, err := cleanVersions([]string{"../evil"}); err == nil {
		t.Fatal("path traversal version should be rejected")
	}
	got, err := cleanVersions([]string{" 1.21.11 ", "1.21.11", "1.16.5"})
	if err != nil || len(got) != 2 {
		t.Fatalf("cleanVersions = %v, %v", got, err)
	}
}

func TestScanTaskUsesData(t *testing.T) {
	// Guard the StartWithResult contract used by the import modal.
	m := NewTaskManager()
	done := make(chan TaskResult, 1)
	m.emit = func(name string, data any) {
		if name == "task:done" {
			done <- data.(TaskResult)
		}
	}
	m.StartWithResult("import-scan", "", func(context.Context, func(TaskProgress)) (any, error) {
		return "payload", nil
	})
	select {
	case result := <-done:
		if result.Data != "payload" {
			t.Fatalf("data = %#v", result.Data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("task did not finish")
	}
}

func TestVerifyLocalUsesOfflineScan(t *testing.T) {
	target, staging := t.TempDir(), t.TempDir()
	writeImportFixture(t, target)
	store, err := instance.NewStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst, err := store.Create(instance.Instance{Name: "Test", VersionID: "test", MaxMemoryMB: 1024})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewLauncherService(store)
	svc.stagingRoot = staging
	svc.targetRoot = target
	events := make(chan TaskResult, 2)
	svc.tasks.emit = func(name string, data any) {
		if name == "task:done" || name == "task:failed" {
			events <- data.(TaskResult)
		}
	}
	if _, err := svc.VerifyLocal(inst.ID); err != nil {
		t.Fatal(err)
	}
	result := waitTask(t, events)
	summary, ok := result.Data.(LocalScanSummary)
	if !ok || summary.Counts.SkipValid != 2 || summary.Counts.Missing != 0 || summary.Counts.Invalid != 0 {
		t.Fatalf("verify summary = %#v", result.Data)
	}
}
