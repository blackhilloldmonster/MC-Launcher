package download

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mc-launcher/internal/meta"
)

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

func TestDownloadWritesAndVerifies(t *testing.T) {
	files := map[string][]byte{
		"/a.jar": []byte("alpha"),
		"/b.jar": []byte("beta"),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	dir := t.TempDir()
	units := []File{
		{URL: srv.URL + "/a.jar", Path: filepath.Join(dir, "a.jar"), SHA1: sha1Hex(files["/a.jar"]), Size: int64(len(files["/a.jar"]))},
		{URL: srv.URL + "/b.jar", Path: filepath.Join(dir, "b.jar"), SHA1: sha1Hex(files["/b.jar"]), Size: int64(len(files["/b.jar"]))},
	}
	var mu sync.Mutex
	var last Progress
	d := New(srv.Client())
	d.Concurrency = 2
	d.Retries = 1
	d.Progress = func(p Progress) {
		mu.Lock()
		last = p
		mu.Unlock()
	}
	if err := d.Download(t.Context(), units); err != nil {
		t.Fatal(err)
	}
	for _, unit := range units {
		got, err := os.ReadFile(unit.Path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(files[strings.TrimPrefix(unit.URL, srv.URL)]) {
			t.Fatalf("%s content = %q", unit.Path, got)
		}
		if _, err := os.Stat(unit.Path + ".part"); !os.IsNotExist(err) {
			t.Fatalf("%s.part should not exist", unit.Path)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if last.Done != 2 || last.Failed != 0 {
		t.Fatalf("progress = %+v", last)
	}
	if last.BytesDone != int64(len(files["/a.jar"])+len(files["/b.jar"])) {
		t.Fatalf("bytes done = %d", last.BytesDone)
	}
}

func TestDownloadSkipsExisting(t *testing.T) {
	var requests int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		_, _ = w.Write([]byte("alpha"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "a.jar")
	if err := os.WriteFile(path, []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := New(srv.Client())
	d.Retries = 1
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/a.jar",
		Path: path,
		SHA1: sha1Hex([]byte("alpha")),
		Size: 5,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&requests) != 0 {
		t.Fatalf("requests = %d, want 0", requests)
	}
}

func TestDownloadRetries(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("alpha"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := New(srv.Client())
	d.Retries = 2
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/a.jar",
		Path: filepath.Join(dir, "a.jar"),
		SHA1: sha1Hex([]byte("alpha")),
		Size: 5,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&attempts) != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestDownloadHashMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("wrong"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := New(srv.Client())
	d.Retries = 1
	path := filepath.Join(dir, "a.jar")
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/a.jar",
		Path: path,
		SHA1: sha1Hex([]byte("alpha")),
		Size: 5,
	}})
	if err == nil {
		t.Fatal("expected hash error")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("final file should not exist: %v", statErr)
	}
}

func TestDownloadCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("alpha"))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	d := New(srv.Client())
	err := d.Download(ctx, []File{{
		URL:  srv.URL + "/a.jar",
		Path: filepath.Join(t.TempDir(), "a.jar"),
	}})
	if err == nil {
		t.Fatal("expected context cancellation")
	}
}

func TestDownloadCancelKeepsCompleted(t *testing.T) {
	slowStarted := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow.jar" {
			close(slowStarted)
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte("alpha"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	donePath := filepath.Join(dir, "done.jar")
	slowPath := filepath.Join(dir, "slow.jar")
	ctx, cancel := context.WithCancel(t.Context())
	d := New(srv.Client())
	d.Concurrency = 1
	errCh := make(chan error, 1)
	go func() {
		errCh <- d.Download(ctx, []File{
			{URL: srv.URL + "/done.jar", Path: donePath},
			{URL: srv.URL + "/slow.jar", Path: slowPath},
		})
	}()

	select {
	case <-slowStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("slow request did not start")
	}
	cancel()
	if err := <-errCh; err == nil {
		t.Fatal("expected context cancellation")
	}
	if data, err := os.ReadFile(donePath); err != nil || string(data) != "alpha" {
		t.Fatalf("completed file not kept: data=%q err=%v", data, err)
	}
	if _, err := os.Stat(slowPath); !os.IsNotExist(err) {
		t.Fatalf("canceled file should not be final: %v", err)
	}
}

func TestDownloadProgressInFlight(t *testing.T) {
	body := make([]byte, 64*1024)
	for i := range body {
		body[i] = byte(i)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 8; i++ {
			_, _ = w.Write(body[i*8192 : (i+1)*8192])
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(30 * time.Millisecond)
		}
	}))
	defer srv.Close()

	progress := make(chan Progress, 64)
	d := New(srv.Client())
	d.Concurrency = 1
	d.Progress = func(p Progress) {
		select {
		case progress <- p:
		default:
		}
	}
	done := make(chan error, 1)
	go func() {
		done <- d.Download(context.Background(), []File{{
			URL:  srv.URL,
			Path: filepath.Join(t.TempDir(), "progress.bin"),
			Size: int64(len(body)),
		}})
	}()

	sawInFlight := false
	sawSpeed := false
	for {
		select {
		case p := <-progress:
			if p.BytesDone > 0 && p.BytesDone < p.BytesTotal {
				sawInFlight = true
			}
			if p.SpeedBPS > 0 {
				sawSpeed = true
			}
		case err := <-done:
			if err != nil {
				t.Fatalf("Download: %v", err)
			}
			if !sawInFlight {
				t.Fatal("no in-flight byte progress before completion")
			}
			if !sawSpeed {
				t.Fatal("no speed reported")
			}
			return
		case <-time.After(5 * time.Second):
			t.Fatal("download did not finish")
		}
	}
}

func TestPlanVersion(t *testing.T) {
	version, err := meta.LoadVersionDir("../../testdata/versions", "1.16.5")
	if err != nil {
		t.Fatal(err)
	}
	env := meta.Environment{OS: "osx", Arch: "x86", OSVersion: "12.4", Features: map[string]bool{}}
	dir := t.TempDir()
	files, err := PlanVersion(version, env, Dirs{
		MinecraftDir: dir,
		LibrariesDir: filepath.Join(dir, "libraries"),
		AssetsDir:    filepath.Join(dir, "assets"),
		VersionsDir:  filepath.Join(dir, "versions"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 40 {
		t.Fatalf("files = %d, want >= 40", len(files))
	}
	var client, lib, native, logging, index bool
	for _, file := range files {
		switch {
		case strings.HasSuffix(file.Path, "/1.16.5.jar"):
			client = true
		case strings.Contains(file.Path, "/libraries/org/lwjgl/lwjgl/3.2.1/lwjgl-3.2.1.jar"):
			lib = true
		case strings.Contains(file.Path, "lwjgl-3.2.1-natives-macos.jar"):
			native = true
		case strings.Contains(file.Path, "/assets/log_configs/"):
			logging = true
		case strings.Contains(file.Path, "/assets/indexes/1.16.json"):
			index = true
		}
	}
	if !client || !lib || !native || !logging || !index {
		t.Fatalf("plan missing files: client=%v lib=%v native=%v logging=%v index=%v", client, lib, native, logging, index)
	}
}

func TestPlanAssets(t *testing.T) {
	doc := &AssetIndexDoc{Objects: map[string]AssetObject{
		"minecraft/lang/zh_cn.json":  {Hash: "aabbccddeeff00112233445566778899aabbccdd", Size: 42},
		"minecraft/sounds/click.ogg": {Hash: "00112233445566778899aabbccddeeff00112233", Size: 7},
	}}
	dir := t.TempDir()
	files, err := PlanAssets(doc, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %d, want 2", len(files))
	}
	if files[0].URL != "https://resources.download.minecraft.net/aa/aabbccddeeff00112233445566778899aabbccdd" {
		t.Fatalf("url = %s", files[0].URL)
	}
	if !files[0].SkipHashOnSizeMatch {
		t.Fatal("assets should skip hash when size matches")
	}
	if filepath.Base(files[1].Path) != "00112233445566778899aabbccddeeff00112233" {
		t.Fatalf("path = %s", files[1].Path)
	}
}

func TestPlanAssetsDeduplicatesByHash(t *testing.T) {
	doc := &AssetIndexDoc{Objects: map[string]AssetObject{
		"minecraft/lang/zh_cn.json":  {Hash: "aabbccddeeff00112233445566778899aabbccdd", Size: 42},
		"minecraft/lang/zh_tw.json":  {Hash: "aabbccddeeff00112233445566778899aabbccdd", Size: 42},
		"minecraft/sounds/click.ogg": {Hash: "00112233445566778899aabbccddeeff00112233", Size: 7},
	}}
	files, err := PlanAssets(doc, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %d, want 2 unique objects", len(files))
	}
}

func TestFetchAssetIndex(t *testing.T) {
	body := []byte(`{"objects":{"minecraft/lang/zh_cn.json":{"hash":"aabbccddeeff00112233445566778899aabbccdd","size":42}}}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	cache := filepath.Join(t.TempDir(), "indexes", "1.16.json")
	doc, err := FetchAssetIndex(t.Context(), srv.Client(), &meta.AssetIndex{URL: srv.URL + "/1.16.json"}, cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Objects) != 1 {
		t.Fatalf("objects = %d", len(doc.Objects))
	}
	if _, err := os.Stat(cache); err != nil {
		t.Fatal(err)
	}
	var decoded AssetIndexDoc
	data, err := os.ReadFile(cache)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Objects) != 1 {
		t.Fatalf("cached objects = %d", len(decoded.Objects))
	}
}
