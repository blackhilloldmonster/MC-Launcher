// Package download provides the concurrent file downloader used for client
// jars, libraries, assets, and runtime archives. It intentionally depends only
// on the standard library so it can be tested without Wails.
package download

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// File is one download unit. Path is absolute; SHA1/Size are optional but
// recommended. SkipHashOnSizeMatch is used by assets (FR-06).
type File struct {
	URL                 string
	FallbackURLs        []string
	Path                string
	SHA1                string
	SHA256              string
	Size                int64
	SkipHashOnSizeMatch bool
	Optional            bool
}

// Progress is an aggregated snapshot. Callers should throttle UI events.
type Progress struct {
	Stage      string
	Total      int
	Done       int
	Failed     int
	BytesTotal int64
	BytesDone  int64
	SpeedBPS   int64
	ETA        time.Duration
	Current    string
}

// Downloader downloads files with a bounded worker pool.
type Downloader struct {
	Client         *http.Client
	Concurrency    int
	Retries        int
	RequestTimeout time.Duration
	UserAgent      string
	Progress       func(Progress)
}

// New returns a downloader with defaults suitable for the target machine.
func New(client *http.Client) *Downloader {
	if client == nil {
		client = NewHTTPClient()
	}
	return &Downloader{
		Client:         client,
		Concurrency:    8,
		Retries:        3,
		RequestTimeout: 30 * time.Minute,
		UserAgent:      "MC-Launcher/0.0.1 (macOS; offline launcher)",
	}
}

// NewHTTPClient returns a client with connection/header timeouts. The total
// body time is controlled per request by Downloader.RequestTimeout so large
// assets are not cut off by a single global client timeout.
func NewHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{Transport: transport}
}

// Download downloads all required files. Completed files are kept on cancel.
func (d *Downloader) Download(ctx context.Context, files []File) error {
	if d == nil {
		return fmt.Errorf("nil downloader")
	}
	if len(files) == 0 {
		return nil
	}
	client := d.Client
	if client == nil {
		client = NewHTTPClient()
	}
	workers := d.Concurrency
	if workers <= 0 {
		workers = 8
	}
	if workers > len(files) {
		workers = len(files)
	}
	retries := d.Retries
	if retries <= 0 {
		retries = 3
	}

	var totalBytes int64
	for _, file := range files {
		if file.Size > 0 {
			totalBytes += file.Size
		}
	}
	start := time.Now()

	var mu sync.Mutex
	var done, failed int
	var doneBytes int64
	var inFlight int64
	var firstErr error
	report := func(current string) {
		if d.Progress == nil {
			return
		}
		mu.Lock()
		elapsed := time.Since(start)
		bytesDone := doneBytes + atomic.LoadInt64(&inFlight)
		speed := int64(0)
		if elapsed > 0 {
			speed = int64(float64(bytesDone) / elapsed.Seconds())
		}
		var eta time.Duration
		if speed > 0 && totalBytes > bytesDone {
			eta = time.Duration(float64(totalBytes-bytesDone) / float64(speed) * float64(time.Second))
		}
		snapshot := Progress{
			Stage:      "download",
			Total:      len(files),
			Done:       done,
			Failed:     failed,
			BytesTotal: totalBytes,
			BytesDone:  bytesDone,
			SpeedBPS:   speed,
			ETA:        eta,
			Current:    current,
		}
		mu.Unlock()
		d.Progress(snapshot)
	}

	jobs := make(chan File)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for file := range jobs {
				if ctx.Err() != nil {
					return
				}
				err := d.fetch(ctx, client, file, retries, func(delta int64) {
					atomic.AddInt64(&inFlight, delta)
					report(file.Path)
				})
				mu.Lock()
				if err != nil {
					failed++
					if firstErr == nil {
						firstErr = fmt.Errorf("%s: %w", file.Path, err)
					}
				} else {
					done++
					if file.Size > 0 {
						doneBytes += file.Size
					}
				}
				mu.Unlock()
				report(file.Path)
			}
		}()
	}

	for _, file := range files {
		select {
		case jobs <- file:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}
	mu.Lock()
	err := firstErr
	mu.Unlock()
	return err
}

func (d *Downloader) fetch(ctx context.Context, client *http.Client, file File, retries int, onBytes func(int64)) error {
	if file.Path == "" {
		return fmt.Errorf("empty target path")
	}
	if err := os.MkdirAll(filepath.Dir(file.Path), 0o755); err != nil {
		return err
	}
	if info, err := os.Stat(file.Path); err == nil {
		if file.Size > 0 && info.Size() != file.Size {
			if err := os.Remove(file.Path); err != nil {
				return err
			}
		} else if file.SkipHashOnSizeMatch {
			return nil
		} else if file.SHA1 != "" || file.SHA256 != "" {
			ok, err := verifyHashes(file.Path, file.SHA1, file.SHA256)
			if err != nil {
				return err
			}
			if ok {
				return nil
			}
			if err := os.Remove(file.Path); err != nil {
				return err
			}
		} else {
			return nil
		}
	}
	urls := downloadURLs(file)
	if len(urls) == 0 {
		if file.Optional {
			return nil
		}
		return fmt.Errorf("missing download URL")
	}

	var lastErr error
	for _, rawURL := range urls {
		attemptFile := file
		attemptFile.URL = rawURL
		for attempt := 1; attempt <= retries; attempt++ {
			if attempt > 1 {
				select {
				case <-ctx.Done():
					return asDownloadError(ctx.Err(), attemptFile, attempt)
				case <-time.After(retryDelay(attempt - 1)):
				}
			}
			if err := d.downloadOnce(ctx, client, attemptFile, onBytes); err != nil {
				lastErr = asDownloadError(err, attemptFile, attempt)
				var de *DownloadError
				if errors.As(lastErr, &de) {
					if de.Kind == KindCanceled {
						return lastErr
					}
					if !de.Retryable() {
						break
					}
				}
				continue
			}
			return nil
		}
	}
	return lastErr
}

func downloadURLs(file File) []string {
	out := make([]string, 0, 1+len(file.FallbackURLs))
	seen := map[string]bool{}
	for _, rawURL := range append([]string{file.URL}, file.FallbackURLs...) {
		if rawURL == "" || seen[rawURL] {
			continue
		}
		seen[rawURL] = true
		out = append(out, rawURL)
	}
	return out
}

func retryDelay(retry int) time.Duration {
	if retry <= 0 {
		return 0
	}
	base := time.Duration(retry) * time.Second
	return base + time.Duration(rand.Int63n(int64(250*time.Millisecond)))
}

func (d *Downloader) downloadOnce(ctx context.Context, client *http.Client, file File, onBytes func(int64)) error {
	return d.downloadOnceWithResume(ctx, client, file, onBytes, true)
}

func (d *Downloader) downloadOnceWithResume(ctx context.Context, client *http.Client, file File, onBytes func(int64), allowResume bool) error {
	reqCtx := ctx
	if d.RequestTimeout > 0 {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, d.RequestTimeout)
		defer cancel()
	}

	part := file.Path + ".part"
	var resumeOffset int64
	if allowResume {
		if info, err := os.Stat(part); err == nil {
			resumeOffset = info.Size()
			if file.Size > 0 {
				switch {
				case resumeOffset > file.Size:
					if err := os.Remove(part); err != nil {
						return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: err}
					}
					resumeOffset = 0
				case resumeOffset == file.Size:
					if file.SHA1 == "" && file.SHA256 == "" {
						if err := os.Chmod(part, 0o644); err == nil {
							if err := os.Rename(part, file.Path); err == nil {
								return nil
							}
						}
					} else if ok, err := verifyHashes(part, file.SHA1, file.SHA256); err == nil && ok {
						if err := os.Chmod(part, 0o644); err == nil {
							if err := os.Rename(part, file.Path); err == nil {
								return nil
							}
						}
					}
					if err := os.Remove(part); err != nil {
						return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: err}
					}
					resumeOffset = 0
				}
			}
		}
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, file.URL, nil)
	if err != nil {
		return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: err}
	}
	userAgent := d.UserAgent
	if userAgent == "" {
		userAgent = "MC-Launcher/0.0.1"
	}
	req.Header.Set("User-Agent", userAgent)
	if resumeOffset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", resumeOffset))
	}
	resp, err := client.Do(req)
	if err != nil {
		return classifyTransportError(err, file, 0)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && resumeOffset > 0 {
		_ = resp.Body.Close()
		if err := os.Remove(part); err != nil {
			return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: err}
		}
		return d.downloadOnceWithResume(ctx, client, file, onBytes, false)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return &DownloadError{
			Kind:       kindForStatus(resp.StatusCode),
			URL:        file.URL,
			Path:       file.Path,
			StatusCode: resp.StatusCode,
			Err:        fmt.Errorf("%s returned HTTP %d", file.URL, resp.StatusCode),
		}
	}

	appendMode := resp.StatusCode == http.StatusPartialContent && resumeOffset > 0
	if appendMode {
		start, ok := contentRangeStart(resp.Header.Get("Content-Range"))
		if !ok || start != resumeOffset {
			_ = resp.Body.Close()
			_ = os.Remove(part)
			return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: fmt.Errorf("invalid Content-Range %q for resume offset %d", resp.Header.Get("Content-Range"), resumeOffset)}
		}
	} else {
		resumeOffset = 0
	}

	hasher := sha1.New()
	hasher256 := sha256.New()
	if appendMode {
		if err := hashFileInto(part, hasher, hasher256); err != nil {
			return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: err}
		}
	}
	flags := os.O_CREATE | os.O_WRONLY
	if appendMode {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: err}
	}
	var reported int64
	if appendMode && resumeOffset > 0 {
		reported = resumeOffset
		if onBytes != nil {
			onBytes(resumeOffset)
		}
	}
	defer func() {
		if reported > 0 && onBytes != nil {
			onBytes(-reported)
		}
	}()
	reader := &progressReader{r: resp.Body, onRead: func(n int) {
		if onBytes == nil || n <= 0 {
			return
		}
		reported += int64(n)
		onBytes(int64(n))
	}}
	written, copyErr := io.Copy(io.MultiWriter(f, hasher, hasher256), reader)
	reader.flush()
	closeErr := f.Close()
	if copyErr != nil {
		if errors.Is(copyErr, io.ErrUnexpectedEOF) {
			return &DownloadError{Kind: KindTruncated, URL: file.URL, Path: file.Path, Err: copyErr}
		}
		return classifyTransportError(copyErr, file, 0)
	}
	if closeErr != nil {
		return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: closeErr}
	}
	if file.Size > 0 && resumeOffset+written != file.Size {
		return &DownloadError{Kind: KindTruncated, URL: file.URL, Path: file.Path, Err: fmt.Errorf("size mismatch: got %d, want %d", resumeOffset+written, file.Size)}
	}
	if file.SHA1 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, file.SHA1) {
			_ = os.Remove(part)
			return &DownloadError{Kind: KindChecksum, URL: file.URL, Path: file.Path, Err: fmt.Errorf("sha1 mismatch: got %s, want %s", got, file.SHA1)}
		}
	}
	if file.SHA256 != "" {
		got := hex.EncodeToString(hasher256.Sum(nil))
		if !strings.EqualFold(got, file.SHA256) {
			_ = os.Remove(part)
			return &DownloadError{Kind: KindChecksum, URL: file.URL, Path: file.Path, Err: fmt.Errorf("sha256 mismatch: got %s, want %s", got, file.SHA256)}
		}
	}
	if err := os.Chmod(part, 0o644); err != nil {
		return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: err}
	}
	if err := os.Rename(part, file.Path); err != nil {
		return &DownloadError{Kind: KindIO, URL: file.URL, Path: file.Path, Err: err}
	}
	return nil
}

func hashFileInto(path string, h1, h256 io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(io.MultiWriter(h1, h256), f)
	return err
}

func contentRangeStart(value string) (int64, bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "bytes ") {
		return 0, false
	}
	rest := strings.TrimPrefix(value, "bytes ")
	dash := strings.IndexByte(rest, '-')
	if dash <= 0 {
		return 0, false
	}
	start, err := strconv.ParseInt(rest[:dash], 10, 64)
	if err != nil {
		return 0, false
	}
	return start, true
}

type progressReader struct {
	r       io.Reader
	onRead  func(int)
	pending int
	last    time.Time
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.pending += n
		if p.onRead != nil && time.Since(p.last) >= 100*time.Millisecond {
			p.last = time.Now()
			p.onRead(p.pending)
			p.pending = 0
		}
	}
	return n, err
}

func (p *progressReader) flush() {
	if p.pending > 0 && p.onRead != nil {
		p.onRead(p.pending)
		p.pending = 0
	}
}

func verifyHashes(path, wantSHA1, wantSHA256 string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h1 := sha1.New()
	h256 := sha256.New()
	if _, err := io.Copy(io.MultiWriter(h1, h256), f); err != nil {
		return false, err
	}
	if wantSHA1 != "" && !strings.EqualFold(hex.EncodeToString(h1.Sum(nil)), wantSHA1) {
		return false, nil
	}
	if wantSHA256 != "" && !strings.EqualFold(hex.EncodeToString(h256.Sum(nil)), wantSHA256) {
		return false, nil
	}
	return true, nil
}
