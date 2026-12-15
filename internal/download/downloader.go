// Package download provides the concurrent file downloader used for client
// jars, libraries, assets, and runtime archives. It intentionally depends only
// on the standard library so it can be tested without Wails.
package download

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// File is one download unit. Path is absolute; SHA1/Size are optional but
// recommended. SkipHashOnSizeMatch is used by assets (FR-06).
type File struct {
	URL                 string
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
	Client      *http.Client
	Concurrency int
	Retries     int
	UserAgent   string
	Progress    func(Progress)
}

// New returns a downloader with defaults suitable for the target machine.
func New(client *http.Client) *Downloader {
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	return &Downloader{
		Client:      client,
		Concurrency: 8,
		Retries:     3,
		UserAgent:   "MC-Launcher/0.0.1 (macOS; offline launcher)",
	}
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
		client = &http.Client{Timeout: 0}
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
	if file.URL == "" {
		if file.Optional {
			return nil
		}
		return fmt.Errorf("missing download URL")
	}

	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		if err := d.downloadOnce(ctx, client, file, onBytes); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

func (d *Downloader) downloadOnce(ctx context.Context, client *http.Client, file File, onBytes func(int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, file.URL, nil)
	if err != nil {
		return err
	}
	userAgent := d.UserAgent
	if userAgent == "" {
		userAgent = "MC-Launcher/0.0.1"
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d", file.URL, resp.StatusCode)
	}

	part := file.Path + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	var current int64
	defer func() {
		if current > 0 && onBytes != nil {
			onBytes(-current)
		}
	}()
	reader := &progressReader{r: resp.Body, onRead: func(n int) {
		if onBytes == nil || n <= 0 {
			return
		}
		current += int64(n)
		onBytes(int64(n))
	}}
	hasher := sha1.New()
	hasher256 := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher, hasher256), reader)
	reader.flush()
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return closeErr
	}
	if file.Size > 0 && written != file.Size {
		_ = os.Remove(part)
		return fmt.Errorf("size mismatch: got %d, want %d", written, file.Size)
	}
	if file.SHA1 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, file.SHA1) {
			_ = os.Remove(part)
			return fmt.Errorf("sha1 mismatch: got %s, want %s", got, file.SHA1)
		}
	}
	if file.SHA256 != "" {
		got := hex.EncodeToString(hasher256.Sum(nil))
		if !strings.EqualFold(got, file.SHA256) {
			_ = os.Remove(part)
			return fmt.Errorf("sha256 mismatch: got %s, want %s", got, file.SHA256)
		}
	}
	if err := os.Chmod(part, 0o644); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, file.Path)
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
