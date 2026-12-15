package launch

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"mc-launcher/internal/meta"
)

func TestExtractNatives(t *testing.T) {
	dir := t.TempDir()
	jarPath := filepath.Join(dir, "libs", "natives.jar")
	if err := os.MkdirAll(filepath.Dir(jarPath), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(jarPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{
		"libfoo.dylib":         "native",
		"META-INF/MANIFEST.MF": "ignored",
		"exclude/readme.txt":   "ignored",
		"nested/libbar.dylib":  "native2",
	} {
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

	natives := filepath.Join(dir, "game", "natives")
	err = ExtractNatives([]meta.ResolvedLibrary{{
		Name:           "org.example:foo:natives-macos",
		Native:         true,
		NativeArtifact: &meta.Download{Path: "natives.jar"},
		Extract:        &meta.Extract{Exclude: []string{"exclude/"}},
	}}, filepath.Join(dir, "libs"), natives)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"libfoo.dylib", "nested/libbar.dylib"} {
		if _, err := os.Stat(filepath.Join(natives, filepath.FromSlash(name))); err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(natives, "META-INF", "MANIFEST.MF")); !os.IsNotExist(err) {
		t.Fatalf("META-INF should be skipped: %v", err)
	}
	if _, err := os.Stat(filepath.Join(natives, "exclude", "readme.txt")); !os.IsNotExist(err) {
		t.Fatalf("excluded entry should be skipped: %v", err)
	}
}

func TestExtractNativesRejectsZipSlip(t *testing.T) {
	dir := t.TempDir()
	jarPath := filepath.Join(dir, "libs", "evil.jar")
	if err := os.MkdirAll(filepath.Dir(jarPath), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(jarPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../escape.dylib")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("bad"))
	_ = zw.Close()
	_ = f.Close()
	err = ExtractNatives([]meta.ResolvedLibrary{{
		Name:           "evil",
		Native:         true,
		NativeArtifact: &meta.Download{Path: "evil.jar"},
	}}, filepath.Join(dir, "libs"), filepath.Join(dir, "natives"))
	if err == nil {
		t.Fatal("expected zip-slip error")
	}
}
