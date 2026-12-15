package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

func rawEntry(url string, data []byte, executable bool) fileEntry {
	entry := fileEntry{Type: "file", Executable: executable}
	entry.Downloads.Raw = &rawFile{URL: url, SHA1: sha1Hex(data), Size: int64(len(data))}
	return entry
}

func TestPackageSynthetic(t *testing.T) {
	java := []byte("#!/bin/sh\necho java\n")
	dylib := []byte("dylib")
	license := []byte("license")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/all.json":
			c := component{}
			c.Manifest.URL = srv.URL + "/manifest.json"
			c.Version.Name = "17.0.1-test"
			_ = json.NewEncoder(w).Encode(allJSON{
				"mac-os": map[string][]component{"test-runtime": {c}},
			})
		case "/manifest.json":
			files := map[string]fileEntry{
				"jre.bundle/Contents/Home/bin":                {Type: "directory"},
				"jre.bundle/Contents/Home/legal":              {Type: "directory"},
				"jre.bundle/Contents/Home/bin/java":           rawEntry(srv.URL+"/java", java, true),
				"jre.bundle/Contents/Home/lib/server.dylib":   rawEntry(srv.URL+"/dylib", dylib, false),
				"jre.bundle/Contents/Home/legal/LICENSE":      rawEntry(srv.URL+"/license", license, false),
				"jre.bundle/Contents/Home/legal/LICENSE-link": {Type: "link", Target: "LICENSE"},
			}
			_ = json.NewEncoder(w).Encode(manifest{Files: files})
		case "/java":
			_, _ = w.Write(java)
		case "/dylib":
			_, _ = w.Write(dylib)
		case "/license":
			_, _ = w.Write(license)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	out := t.TempDir()
	result, err := Package(t.Context(), Options{
		AllJSONURL:    srv.URL + "/all.json",
		Component:     "test-runtime",
		Platform:      "mac-os",
		PlatformLabel: "macos-x86_64",
		OutDir:        out,
		BaseURL:       srv.URL,
		MajorVersion:  17,
	})
	if err != nil {
		t.Fatalf("Package: %v", err)
	}
	if result.Entries != 6 {
		t.Fatalf("entries = %d, want 6", result.Entries)
	}
	if result.SymlinkCount != 1 {
		t.Fatalf("symlinks = %d, want 1", result.SymlinkCount)
	}

	f, err := os.Open(result.TarPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var javaMode int64
	var linkTarget string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch hdr.Name {
		case "jre.bundle/Contents/Home/bin/java":
			javaMode = hdr.Mode
		case "jre.bundle/Contents/Home/legal/LICENSE-link":
			if hdr.Typeflag != tar.TypeSymlink {
				t.Fatalf("link type = %d, want symlink", hdr.Typeflag)
			}
			linkTarget = hdr.Linkname
		}
	}
	if javaMode&0o111 == 0 {
		t.Fatalf("bin/java mode = %o, want executable", javaMode)
	}
	if linkTarget != "LICENSE" {
		t.Fatalf("link target = %q, want LICENSE", linkTarget)
	}

	var idx index
	data, err := os.ReadFile(filepath.Join(out, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &idx); err != nil {
		t.Fatal(err)
	}
	if len(idx.Runtimes) != 1 {
		t.Fatalf("runtimes = %d, want 1", len(idx.Runtimes))
	}
	rt := idx.Runtimes[0]
	if rt.Component != "test-runtime" || rt.MajorVersion != 17 || rt.Platform != "macos-x86_64" {
		t.Fatalf("unexpected runtime: %+v", rt)
	}
	if rt.Entries != 6 || rt.SymlinkCount != 1 {
		t.Fatalf("index counts = %d/%d, want 6/1", rt.Entries, rt.SymlinkCount)
	}
	if rt.Archive.URL != srv.URL+"/test-runtime/macos-x86_64.tar.gz" {
		t.Fatalf("archive URL = %q", rt.Archive.URL)
	}
	if rt.JavaBin != "jre.bundle/Contents/Home/bin/java" {
		t.Fatalf("javaBin = %q", rt.JavaBin)
	}
}

func TestSafeJoinRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	if _, err := safeJoin(root, "../escape"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := safeJoin(root, "/absolute"); err == nil {
		t.Fatal("expected absolute rejection")
	}
}

func TestMajorVersionFor(t *testing.T) {
	cases := map[string]int{
		"jre-legacy":           8,
		"java-runtime-alpha":   16,
		"java-runtime-beta":    17,
		"java-runtime-gamma":   17,
		"java-runtime-delta":   21,
		"java-runtime-epsilon": 25,
	}
	for component, want := range cases {
		if got := majorVersionFor(component); got != want {
			t.Fatalf("%s = %d, want %d", component, got, want)
		}
	}
}
