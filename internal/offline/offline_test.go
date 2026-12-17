package offline

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func testVersion(t *testing.T, source string) (versionJSON, clientJar []byte) {
	t.Helper()
	clientJar = []byte("alpha")
	sum := sha1.Sum(clientJar)
	versionJSON = []byte(`{"id":"test","mainClass":"net.minecraft.client.main.Main","downloads":{"client":{"url":"https://example.invalid/test.jar","sha1":"` + hex.EncodeToString(sum[:]) + `","size":5}}}`)
	dir := filepath.Join(source, "versions", "test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.json"), versionJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.jar"), clientJar, 0o644); err != nil {
		t.Fatal(err)
	}
	return versionJSON, clientJar
}

func TestScanAndImportDirectory(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	_, _ = testVersion(t, source)
	scan, err := Scan(context.Background(), ScanOptions{
		SourcePath: source, TargetRoot: target, StagingRoot: staging,
		Versions: []string{"test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if scan.Counts.Total != 2 || scan.Counts.Copy != 2 || scan.Counts.SkipValid != 0 {
		t.Fatalf("scan counts = %+v", scan.Counts)
	}
	report, err := Import(context.Background(), scan, ImportPolicy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Copied != 2 || report.Skipped != 0 || report.Replaced != 0 {
		t.Fatalf("report = %+v", report)
	}
	if data, err := os.ReadFile(filepath.Join(target, "versions/test/test.jar")); err != nil || string(data) != "alpha" {
		t.Fatalf("client not imported: %q %v", data, err)
	}
	if _, err := os.Stat(report.ReportPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(scan.StagingDir, "scan.json")); err != nil {
		t.Fatal(err)
	}
}

func TestScanDetectsValidTargetAndOverwriteInvalid(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	_, _ = testVersion(t, source)
	if err := os.MkdirAll(filepath.Join(target, "versions/test"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "versions/test/test.jar"), []byte("wrong"), 0o644); err != nil {
		t.Fatal(err)
	}
	scan, err := Scan(context.Background(), ScanOptions{SourcePath: source, TargetRoot: target, StagingRoot: staging, Versions: []string{"test"}})
	if err != nil {
		t.Fatal(err)
	}
	if scan.Counts.SkipInvalid != 1 {
		t.Fatalf("skip invalid = %d, counts=%+v", scan.Counts.SkipInvalid, scan.Counts)
	}
	report, err := Import(context.Background(), scan, ImportPolicy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Copied != 1 || report.Skipped != 1 {
		t.Fatalf("default report = %+v", report)
	}
	report, err = Import(context.Background(), scan, ImportPolicy{OverwriteInvalid: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Replaced != 1 {
		t.Fatalf("overwrite report = %+v", report)
	}
	if data, err := os.ReadFile(filepath.Join(target, "versions/test/test.jar")); err != nil || string(data) != "alpha" {
		t.Fatalf("invalid target not replaced: %q %v", data, err)
	}
}

func TestScanMissingClientAndZipRejected(t *testing.T) {
	source := t.TempDir()
	_, _ = testVersion(t, source)
	if err := os.Remove(filepath.Join(source, "versions/test/test.jar")); err != nil {
		t.Fatal(err)
	}
	scan, err := Scan(context.Background(), ScanOptions{SourcePath: source, TargetRoot: t.TempDir(), StagingRoot: t.TempDir(), Versions: []string{"test"}})
	if err != nil {
		t.Fatal(err)
	}
	if scan.Counts.Missing != 1 {
		t.Fatalf("missing = %d, counts=%+v", scan.Counts.Missing, scan.Counts)
	}
	if _, err := Scan(context.Background(), ScanOptions{SourcePath: source, TargetRoot: t.TempDir(), StagingRoot: t.TempDir(), Mode: ModeZip}); err == nil {
		t.Fatal("zip mode should be rejected until implemented")
	}
}

func TestScanWritesJSONReport(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	_, _ = testVersion(t, source)
	scan, err := Scan(context.Background(), ScanOptions{SourcePath: source, TargetRoot: target, StagingRoot: staging, Versions: []string{"test"}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(scan.StagingDir, "scan.json"))
	if err != nil {
		t.Fatal(err)
	}
	var decoded ScanResult
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ScanID != scan.ScanID || decoded.Counts.Total != 2 {
		t.Fatalf("decoded scan = %+v", decoded)
	}
}
