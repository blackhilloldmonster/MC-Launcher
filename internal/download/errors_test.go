package download

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func errorKind(t *testing.T, err error) ErrorKind {
	t.Helper()
	var de *DownloadError
	if !errors.As(err, &de) {
		t.Fatalf("error is not *DownloadError: %v", err)
	}
	return de.Kind
}

func TestDownloadHTTP403DoesNotRetry(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 3
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/a.jar",
		Path: filepath.Join(t.TempDir(), "a.jar"),
	}})
	if err == nil {
		t.Fatal("expected 403 error")
	}
	if got := errorKind(t, err); got != KindHTTP403 {
		t.Fatalf("kind = %q, want %q", got, KindHTTP403)
	}
	if atomic.LoadInt32(&attempts) != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
	var de *DownloadError
	if errors.As(err, &de) && de.Retryable() {
		t.Fatal("403 should not be retryable")
	}
}

func TestDownloadHTTP404DoesNotRetry(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		http.NotFound(w, r)
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 3
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/missing.jar",
		Path: filepath.Join(t.TempDir(), "missing.jar"),
	}})
	if err == nil {
		t.Fatal("expected 404 error")
	}
	if got := errorKind(t, err); got != KindHTTP404 {
		t.Fatalf("kind = %q, want %q", got, KindHTTP404)
	}
	if atomic.LoadInt32(&attempts) != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestDownloadHTTP429Retries(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte("alpha"))
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 2
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/a.jar",
		Path: filepath.Join(t.TempDir(), "a.jar"),
		SHA1: sha1Hex([]byte("alpha")),
		Size: 5,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("attempts = %d, want 2", got)
	}
}

func TestDownloadTimeoutKind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(250 * time.Millisecond)
		_, _ = w.Write([]byte("alpha"))
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 1
	d.RequestTimeout = 40 * time.Millisecond
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/slow.jar",
		Path: filepath.Join(t.TempDir(), "slow.jar"),
	}})
	if err == nil {
		t.Fatal("expected timeout")
	}
	if got := errorKind(t, err); got != KindTimeout {
		t.Fatalf("kind = %q, want %q", got, KindTimeout)
	}
}

func TestDownloadTruncatedKind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("abc"))
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 1
	path := filepath.Join(t.TempDir(), "short.jar")
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/short.jar",
		Path: path,
		Size: 5,
	}})
	if err == nil {
		t.Fatal("expected truncation error")
	}
	if got := errorKind(t, err); got != KindTruncated {
		t.Fatalf("kind = %q, want %q", got, KindTruncated)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("unexpected file state: %v", statErr)
	}
}

func TestDownloadChecksumKind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("wrong"))
	}))
	defer srv.Close()

	d := New(srv.Client())
	d.Retries = 1
	err := d.Download(t.Context(), []File{{
		URL:  srv.URL + "/a.jar",
		Path: filepath.Join(t.TempDir(), "a.jar"),
		SHA1: sha1Hex([]byte("alpha")),
		Size: 5,
	}})
	if err == nil {
		t.Fatal("expected checksum error")
	}
	if got := errorKind(t, err); got != KindChecksum {
		t.Fatalf("kind = %q, want %q", got, KindChecksum)
	}
}

func TestDownloadFallsBackToSecondURL(t *testing.T) {
	var first, second int32
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&first, 1)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&second, 1)
		_, _ = w.Write([]byte("alpha"))
	}))
	defer good.Close()

	d := New(good.Client())
	d.Retries = 1
	err := d.Download(t.Context(), []File{{
		URL:          bad.URL + "/a.jar",
		FallbackURLs: []string{good.URL + "/a.jar"},
		Path:         filepath.Join(t.TempDir(), "a.jar"),
		SHA1:         sha1Hex([]byte("alpha")),
		Size:         5,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&first) != 1 || atomic.LoadInt32(&second) != 1 {
		t.Fatalf("attempts first=%d second=%d", first, second)
	}
}
