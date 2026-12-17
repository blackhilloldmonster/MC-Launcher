// Package runtime fetches the user-configured OSS runtime index, installs
// tar.gz packages with symlinks/modes, and resolves local/OSS/system Java.
package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mc-launcher/internal/download"
	"mc-launcher/internal/store"
)

// Index mirrors mcl-runtime/index.json.
type Index struct {
	Schema   int       `json:"schema"`
	Runtimes []Runtime `json:"runtimes"`
}

// Runtime is one runtime package entry.
type Runtime struct {
	Component    string  `json:"component"`
	MajorVersion int     `json:"majorVersion"`
	Platform     string  `json:"platform"`
	Version      string  `json:"version"`
	Archive      Archive `json:"archive"`
	JavaBin      string  `json:"javaBin"`
	SymlinkCount int     `json:"symlinkCount"`
	Entries      int     `json:"entries"`
}

// Archive is the runtime tar.gz metadata.
type Archive struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// FetchIndex loads <baseURL>/index.json with a one-hour cache and ETag
// revalidation. On network failure a stale cache is returned when available.
func FetchIndex(ctx context.Context, client *http.Client, baseURL, cachePath string, maxAge time.Duration) (*Index, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("OSS base URL is empty")
	}
	if cachePath == "" {
		return nil, fmt.Errorf("index cache path is empty")
	}
	if maxAge <= 0 {
		maxAge = time.Hour
	}
	if client == nil {
		client = download.NewHTTPClient()
	}

	var cached *Index
	if data, err := os.ReadFile(cachePath); err == nil {
		var idx Index
		if json.Unmarshal(data, &idx) == nil && len(idx.Runtimes) > 0 {
			cached = &idx
			if info, statErr := os.Stat(cachePath); statErr == nil && time.Since(info.ModTime()) <= maxAge {
				return cached, nil
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/index.json", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MC-Launcher/0.0.1 (macOS; offline launcher)")
	if cached != nil {
		if etag, err := os.ReadFile(cachePath + ".etag"); err == nil {
			req.Header.Set("If-None-Match", strings.TrimSpace(string(etag)))
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		if cached != nil {
			return cached, nil
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && cached != nil {
		_ = os.Chtimes(cachePath, time.Now(), time.Now())
		return cached, nil
	}
	if resp.StatusCode != http.StatusOK {
		if cached != nil {
			return cached, nil
		}
		return nil, fmt.Errorf("%s returned HTTP %d", base+"/index.json", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("decode runtime index: %w", err)
	}
	if len(idx.Runtimes) == 0 {
		return nil, fmt.Errorf("runtime index contains no runtimes")
	}
	if err := store.WriteFileAtomic(cachePath, data, 0o644); err != nil {
		return nil, err
	}
	if etag := resp.Header.Get("ETag"); etag != "" {
		_ = store.WriteFileAtomic(cachePath+".etag", []byte(etag), 0o644)
	}
	return &idx, nil
}

// Find returns the runtime entry for component/platform.
func Find(idx *Index, component, platform string) (Runtime, bool) {
	if idx == nil {
		return Runtime{}, false
	}
	for _, rt := range idx.Runtimes {
		if rt.Component == component && rt.Platform == platform {
			return rt, true
		}
	}
	return Runtime{}, false
}

// LocalJavaPath returns <root>/<component>/<platform>/<javaBin>.
func LocalJavaPath(root, component, platform, javaBin string) string {
	if javaBin == "" {
		javaBin = "jre.bundle/Contents/Home/bin/java"
	}
	return filepath.Join(root, component, platform, filepath.FromSlash(javaBin))
}

// IsExecutable reports whether path exists and has an execute bit.
func IsExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0o111 != 0
}
