package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"mc-launcher/internal/download"
)

func TestPrefetcherLocalNoop(t *testing.T) {
	root := t.TempDir()
	java := LocalJavaPath(root, "test-runtime", "macos-x86_64", "jre.bundle/Contents/Home/bin/java")
	if err := os.MkdirAll(filepath.Dir(java), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(java, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := NewPrefetcher().Prefetch(context.Background(), ResolveOptions{
		Component:    "test-runtime",
		Major:        17,
		Platform:     "macos-x86_64",
		RuntimesRoot: root,
	})
	if err != nil {
		t.Fatalf("Prefetch: %v", err)
	}
	if res.Source != "managed" || res.Path != java {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestPrefetcherWithoutOSSSource(t *testing.T) {
	_, err := NewPrefetcher().Prefetch(context.Background(), ResolveOptions{
		Component:    "test-runtime",
		Major:        17,
		Platform:     "macos-x86_64",
		RuntimesRoot: t.TempDir(),
	})
	if !errors.Is(err, ErrPrefetchUnavailable) {
		t.Fatalf("err = %v, want ErrPrefetchUnavailable", err)
	}
}

func TestPrefetcherDedupesConcurrentInstall(t *testing.T) {
	tarBytes := makeRuntimeTar(t)
	rt := Runtime{
		Component:    "test-runtime",
		MajorVersion: 17,
		Platform:     "macos-x86_64",
		Version:      "17.0.1",
		Archive:      Archive{Size: int64(len(tarBytes)), SHA256: sha256Hex(tarBytes)},
		JavaBin:      "jre.bundle/Contents/Home/bin/java",
		SymlinkCount: 1,
		Entries:      5,
	}
	var indexHits int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			atomic.AddInt32(&indexHits, 1)
			rt.Archive.URL = srv.URL + "/rt.tar.gz"
			_ = json.NewEncoder(w).Encode(Index{Schema: 1, Runtimes: []Runtime{rt}})
		case "/rt.tar.gz":
			_, _ = w.Write(tarBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := NewPrefetcher()
	root := t.TempDir()
	opts := ResolveOptions{
		Component:    "test-runtime",
		Major:        17,
		Platform:     "macos-x86_64",
		RuntimesRoot: root,
		OSSBaseURL:   srv.URL,
		Downloader:   download.New(nil),
	}
	var wg sync.WaitGroup
	results := make([]*Resolved, 2)
	errs := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = p.Prefetch(context.Background(), opts)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if results[i] == nil || results[i].Source != "oss" {
			t.Fatalf("call %d result = %+v", i, results[i])
		}
	}
	if got := atomic.LoadInt32(&indexHits); got != 1 {
		t.Fatalf("index requests = %d, want 1", got)
	}
}
