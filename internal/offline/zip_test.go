package offline

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestScanAndImportZip(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	jar := "alpha"
	versionJSON := `{"id":"test","mainClass":"net.minecraft.client.main.Main","downloads":{"client":{"url":"https://example.invalid/test.jar","sha1":"` + sha1Hex(jar) + `","size":5}}}`
	zipPath := filepath.Join(source, "pack.zip")
	writeZip(t, zipPath, map[string]string{
		"mcl-import.json":         `{"schema":"mcl-import/v1","versions":["test"]}`,
		"versions/test/test.json": versionJSON,
		"versions/test/test.jar":  jar,
	})
	scan, err := Scan(context.Background(), ScanOptions{SourcePath: zipPath, TargetRoot: target, StagingRoot: staging, Mode: ModeZip})
	if err != nil {
		t.Fatal(err)
	}
	if scan.Mode != ModeZip || scan.Counts.Copy != 2 || len(scan.Versions) != 1 || scan.Versions[0] != "test" {
		t.Fatalf("scan = %+v", scan)
	}
	report, err := Import(context.Background(), scan, ImportPolicy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Copied != 2 {
		t.Fatalf("report = %+v", report)
	}
	if data, err := os.ReadFile(filepath.Join(target, "versions/test/test.jar")); err != nil || string(data) != jar {
		t.Fatalf("target = %q, %v", data, err)
	}
}

func TestZipRejectsTraversal(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	zipPath := filepath.Join(source, "bad.zip")
	writeZip(t, zipPath, map[string]string{"../evil": "x"})
	if _, err := Scan(context.Background(), ScanOptions{SourcePath: zipPath, TargetRoot: target, StagingRoot: staging, Mode: ModeZip}); err == nil {
		t.Fatal("traversal ZIP should be rejected")
	}
}

func TestZipRejectsBadManifest(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	zipPath := filepath.Join(source, "bad.zip")
	writeZip(t, zipPath, map[string]string{
		"mcl-import.json":         `{"schema":"mcl-import/v2"}`,
		"versions/test/test.json": `{"id":"test","mainClass":"x"}`,
	})
	_, err := Scan(context.Background(), ScanOptions{SourcePath: zipPath, TargetRoot: target, StagingRoot: staging, Mode: ModeZip})
	if err == nil || !strings.Contains(err.Error(), "unsupported schema") {
		t.Fatalf("err = %v", err)
	}
}

func TestZipWithoutManifestWarns(t *testing.T) {
	source, target, staging := t.TempDir(), t.TempDir(), t.TempDir()
	jar := "alpha"
	versionJSON := `{"id":"test","mainClass":"net.minecraft.client.main.Main","downloads":{"client":{"url":"https://example.invalid/test.jar","sha1":"` + sha1Hex(jar) + `","size":5}}}`
	zipPath := filepath.Join(source, "pack.zip")
	writeZip(t, zipPath, map[string]string{
		"versions/test/test.json": versionJSON,
		"versions/test/test.jar":  jar,
	})
	scan, err := Scan(context.Background(), ScanOptions{SourcePath: zipPath, TargetRoot: target, StagingRoot: staging, Mode: ModeZip})
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Warnings) == 0 || !strings.Contains(scan.Warnings[0], "mcl-import.json") {
		t.Fatalf("warnings = %v", scan.Warnings)
	}
}

func sha1Hex(value string) string {
	sum := sha1.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}
