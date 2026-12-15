package runtime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mc-launcher/internal/download"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func makeRuntimeTar(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	writeDir := func(name string) {
		if err := tw.WriteHeader(&tar.Header{Name: name + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
	}
	writeFile := func(name, body string, mode int64) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	writeDir("jre.bundle/Contents/Home/bin")
	writeDir("jre.bundle/Contents/Home/legal")
	writeFile("jre.bundle/Contents/Home/bin/java", "#!/bin/sh\necho java\n", 0o755)
	writeFile("jre.bundle/Contents/Home/legal/LICENSE", "license", 0o644)
	if err := tw.WriteHeader(&tar.Header{Name: "jre.bundle/Contents/Home/legal/LICENSE-link", Typeflag: tar.TypeSymlink, Linkname: "LICENSE", Mode: 0o777}); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFetchIndexETag(t *testing.T) {
	index := Index{Schema: 1, Runtimes: []Runtime{{Component: "test", MajorVersion: 17, Platform: "macos-x86_64", JavaBin: "jre.bundle/Contents/Home/bin/java"}}}
	body, _ := json.Marshal(index)
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	cache := filepath.Join(t.TempDir(), "index.json")
	idx, err := FetchIndex(t.Context(), srv.Client(), srv.URL, cache, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Runtimes) != 1 {
		t.Fatalf("runtimes = %d", len(idx.Runtimes))
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(cache, old, old)
	idx, err = FetchIndex(t.Context(), srv.Client(), srv.URL, cache, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Runtimes) != 1 {
		t.Fatalf("runtimes after 304 = %d", len(idx.Runtimes))
	}
	if requests < 2 {
		t.Fatalf("requests = %d, want >=2", requests)
	}
}

func TestInstallSynthetic(t *testing.T) {
	tarBytes := makeRuntimeTar(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rt.tar.gz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(tarBytes)
	}))
	defer srv.Close()

	rt := Runtime{
		Component:    "test-runtime",
		MajorVersion: 17,
		Platform:     "macos-x86_64",
		Version:      "17.0.1",
		Archive:      Archive{URL: srv.URL + "/rt.tar.gz", Size: int64(len(tarBytes)), SHA256: sha256Hex(tarBytes)},
		JavaBin:      "jre.bundle/Contents/Home/bin/java",
		SymlinkCount: 1,
		Entries:      5,
	}
	root := t.TempDir()
	target, err := Install(t.Context(), InstallOptions{Runtime: rt, Root: root, Downloader: download.New(srv.Client())})
	if err != nil {
		t.Fatal(err)
	}
	if !IsExecutable(filepath.Join(target, "jre.bundle/Contents/Home/bin/java")) {
		t.Fatal("bin/java is not executable")
	}
	if link, err := os.Readlink(filepath.Join(target, "jre.bundle/Contents/Home/legal/LICENSE-link")); err != nil || link != "LICENSE" {
		t.Fatalf("symlink = %q, err=%v", link, err)
	}
	if _, err := os.Stat(filepath.Join(target, "archive.tar.gz")); !os.IsNotExist(err) {
		t.Fatal("archive should not be in runtime target")
	}
}

func TestResolveLocal(t *testing.T) {
	root := t.TempDir()
	bin := LocalJavaPath(root, "java-runtime-gamma", "macos-x86_64", "jre.bundle/Contents/Home/bin/java")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := Resolve(t.Context(), ResolveOptions{
		Component:    "java-runtime-gamma",
		Major:        17,
		RuntimesRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Source != "managed" || resolved.Path != bin {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestResolveOSSRealPackage(t *testing.T) {
	base := os.Getenv("MC_LAUNCHER_RUNTIME_TEST_BASE_URL")
	if base == "" {
		t.Skip("set MC_LAUNCHER_RUNTIME_TEST_BASE_URL to a jrepackage output server")
	}
	root := t.TempDir()
	res, err := Resolve(context.Background(), ResolveOptions{
		Component:    "java-runtime-gamma",
		Major:        17,
		Platform:     "macos-x86_64",
		RuntimesRoot: filepath.Join(root, "runtimes"),
		OSSBaseURL:   base,
		Downloader:   download.New(nil),
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.Source != "oss" || res.Major != 17 || res.Version == "" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
	info, err := os.Stat(res.Path)
	if err != nil {
		t.Fatalf("java path: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("java is not executable: %v", info.Mode())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(res.Path)), "lib", "server", "libjvm.dylib")); err != nil {
		t.Fatalf("installed runtime missing libjvm: %v", err)
	}
}

func TestResolveSystem(t *testing.T) {
	dir := t.TempDir()
	java := filepath.Join(dir, "java")
	script := "#!/bin/sh\necho 'openjdk version \"21.0.1\" 2024-01-01' >&2\necho 'os.arch = x86_64'\n"
	if err := os.WriteFile(java, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := Resolve(t.Context(), ResolveOptions{
		Component:       "java-runtime-delta",
		Major:           21,
		SystemJavaPaths: []string{java},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Source != "system" || resolved.Major != 21 {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestResolveOSS(t *testing.T) {
	tarBytes := makeRuntimeTar(t)
	rt := Runtime{
		Component:    "test-runtime",
		MajorVersion: 17,
		Platform:     "macos-x86_64",
		Version:      "17.0.1",
		Archive:      Archive{URL: "", Size: int64(len(tarBytes)), SHA256: sha256Hex(tarBytes)},
		JavaBin:      "jre.bundle/Contents/Home/bin/java",
		SymlinkCount: 1,
		Entries:      5,
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			rt.Archive.URL = srv.URL + "/rt.tar.gz"
			_ = json.NewEncoder(w).Encode(Index{Schema: 1, Runtimes: []Runtime{rt}})
		case "/rt.tar.gz":
			_, _ = w.Write(tarBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root := t.TempDir()
	resolved, err := Resolve(context.Background(), ResolveOptions{
		Component:    "test-runtime",
		Major:        17,
		RuntimesRoot: root,
		OSSBaseURL:   srv.URL,
		Client:       srv.Client(),
		Downloader:   download.New(srv.Client()),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Source != "oss" || !IsExecutable(resolved.Path) {
		t.Fatalf("resolved = %+v", resolved)
	}
}
