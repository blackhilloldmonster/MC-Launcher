package runtime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"mc-launcher/internal/download"
)

func makeTemurinTar(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	addDir := func(name string) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755})
	}
	addFile := func(name string, body []byte, mode int64) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(body))})
		_, _ = tw.Write(body)
	}
	addDir("jdk-test-jre/Contents/")
	addDir("jdk-test-jre/Contents/Home/")
	addDir("jdk-test-jre/Contents/Home/bin/")
	addDir("jdk-test-jre/Contents/Home/legal/")
	addFile("jdk-test-jre/Contents/Home/bin/java", []byte("#!/bin/sh\n"), 0o755)
	addFile("jdk-test-jre/Contents/Home/legal/LICENSE", []byte("license"), 0o644)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallSource(t *testing.T) {
	body := makeTemurinTar(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	root := t.TempDir()
	source := Source{
		ID: "test", Label: "test", Major: 17, Component: "java-runtime-gamma",
		Platform: "macos-x86_64", URL: srv.URL + "/runtime.tar.gz", SHA256: sha256Hex(body),
	}
	target, err := InstallSource(context.Background(), source, root, download.New(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(target, "jre.bundle", "Contents", "Home", "bin", "java")
	if !IsExecutable(java) {
		t.Fatalf("java missing: %s", java)
	}
	if _, err := os.Stat(filepath.Join(target, "jre.bundle", "Contents", "Home", "legal")); err != nil {
		t.Fatal(err)
	}
	if err := RemoveRuntime(root, "java-runtime-gamma", "macos-x86_64"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("runtime still exists: %v", err)
	}
}

func TestFindJavaHome(t *testing.T) {
	root := t.TempDir()
	java := filepath.Join(root, "jdk", "Contents", "Home", "bin", "java")
	if err := os.MkdirAll(filepath.Dir(java), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(java, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	home, err := findJavaHome(root)
	if err != nil {
		t.Fatal(err)
	}
	if home != filepath.Join(root, "jdk", "Contents", "Home") {
		t.Fatalf("home = %s", home)
	}
}

func TestInstallSourceRealTemurin(t *testing.T) {
	if os.Getenv("MC_LAUNCHER_REAL_RUNTIME_TEST") == "" {
		t.Skip("set MC_LAUNCHER_REAL_RUNTIME_TEST=1 to download a real Temurin JRE")
	}
	source, ok := FindSource("temurin-17-x64")
	if !ok {
		t.Fatal("temurin-17-x64 not found")
	}
	target, err := InstallSource(context.Background(), source, t.TempDir(), download.New(nil))
	if err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(target, "jre.bundle", "Contents", "Home", "bin", "java")
	if !IsExecutable(java) {
		t.Fatalf("java missing: %s", java)
	}
	if _, err := os.Stat(filepath.Join(target, "jre.bundle", "Contents", "Home", "legal")); err != nil {
		t.Fatalf("legal missing: %v", err)
	}
	t.Logf("installed Temurin 17 at %s", target)
}

func TestSourcesIncludeBothArchitectures(t *testing.T) {
	var x64, arm64 bool
	for _, source := range Sources() {
		switch source.Platform {
		case "macos-x86_64":
			x64 = true
		case "macos-arm64":
			arm64 = true
		}
	}
	if !x64 || !arm64 {
		t.Fatalf("sources missing architecture: x64=%v arm64=%v", x64, arm64)
	}
	if _, ok := FindSource("temurin-8-arm64"); ok {
		t.Fatal("Java 8 must not offer arm64")
	}
	if _, ok := FindSource("temurin-21-arm64"); !ok {
		t.Fatal("arm64 Java 21 source missing")
	}
}

func TestInstallSourceRealTemurinARM64(t *testing.T) {
	if os.Getenv("MC_LAUNCHER_REAL_RUNTIME_TEST") == "" {
		t.Skip("set MC_LAUNCHER_REAL_RUNTIME_TEST=1 to download a real Temurin JRE")
	}
	if HostArch() != "arm64" {
		t.Skip("arm64 host required")
	}
	source, ok := FindSource("temurin-21-arm64")
	if !ok {
		t.Fatal("temurin-21-arm64 not found")
	}
	target, err := InstallSource(context.Background(), source, t.TempDir(), download.New(nil))
	if err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(target, "jre.bundle", "Contents", "Home", "bin", "java")
	info, err := DetectJava(context.Background(), java)
	if err != nil {
		t.Fatal(err)
	}
	if info.Major != 21 || info.Arch != "aarch64" {
		t.Fatalf("java info = %+v", info)
	}
	t.Logf("installed and executed Temurin 21 arm64: %+v", info)
}
