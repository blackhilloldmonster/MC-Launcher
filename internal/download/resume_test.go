package download

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestDownloadResumesPartialPart(t *testing.T) {
	data := []byte("alpha")
	dir := t.TempDir()
	path := filepath.Join(dir, "a.jar")
	if err := os.WriteFile(path+".part", data[:2], 0o644); err != nil {
		t.Fatal(err)
	}
	var seen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.Header.Get("Range"))
		if got := r.Header.Get("Range"); got != "bytes=2-" {
			t.Errorf("Range = %q, want bytes=2-", got)
		}
		w.Header().Set("Content-Range", "bytes 2-4/5")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[2:])
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 1
	if err := d.Download(t.Context(), []File{{URL: srv.URL + "/a.jar", Path: path, SHA1: sha1Hex(data), Size: int64(len(data))}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(data) {
		t.Fatalf("content = %q", got)
	}
	if seen.Load() != "bytes=2-" {
		t.Fatalf("server did not see Range header")
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Fatalf("part should be removed after commit: %v", err)
	}
}

func TestDownloadRestartsWhenRangeIgnored(t *testing.T) {
	data := []byte("alpha")
	dir := t.TempDir()
	path := filepath.Join(dir, "a.jar")
	if err := os.WriteFile(path+".part", data[:2], 0o644); err != nil {
		t.Fatal(err)
	}
	var seen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.Header.Get("Range"))
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 1
	if err := d.Download(t.Context(), []File{{URL: srv.URL + "/a.jar", Path: path, SHA1: sha1Hex(data), Size: int64(len(data))}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(data) {
		t.Fatalf("content = %q", got)
	}
	if seen.Load() != "bytes=2-" {
		t.Fatalf("server did not see Range header")
	}
}

func TestDownloadRange416Restarts(t *testing.T) {
	data := []byte("alpha")
	dir := t.TempDir()
	path := filepath.Join(dir, "a.jar")
	if err := os.WriteFile(path+".part", data[:2], 0o644); err != nil {
		t.Fatal(err)
	}
	var requests int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		if r.Header.Get("Range") != "" {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 1
	if err := d.Download(t.Context(), []File{{URL: srv.URL + "/a.jar", Path: path, SHA1: sha1Hex(data), Size: int64(len(data))}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(data) {
		t.Fatalf("content = %q", got)
	}
	if got := atomic.LoadInt32(&requests); got != 2 {
		t.Fatalf("requests = %d, want 2", got)
	}
}

func TestDownloadResumesAfterTruncatedResponse(t *testing.T) {
	data := []byte("alpha")
	dir := t.TempDir()
	path := filepath.Join(dir, "a.jar")
	if err := os.WriteFile(path+".part", data[:2], 0o644); err != nil {
		t.Fatal(err)
	}
	var requests int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		switch r.Header.Get("Range") {
		case "bytes=2-":
			w.Header().Set("Content-Range", "bytes 2-4/5")
			w.Header().Set("Content-Length", "3")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[2:4]) // intentionally short
		case "bytes=4-":
			w.Header().Set("Content-Range", "bytes 4-4/5")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[4:])
		default:
			t.Errorf("unexpected Range %q", r.Header.Get("Range"))
		}
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 2
	if err := d.Download(t.Context(), []File{{URL: srv.URL + "/a.jar", Path: path, SHA1: sha1Hex(data), Size: int64(len(data))}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(data) {
		t.Fatalf("content = %q", got)
	}
	if got := atomic.LoadInt32(&requests); got != 2 {
		t.Fatalf("requests = %d, want 2", got)
	}
}
