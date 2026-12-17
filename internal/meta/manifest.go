package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"mc-launcher/internal/store"
)

const (
	// ManifestURL is the only fixed metadata address. Version JSON URLs must
	// come from the manifest, never from string concatenation.
	ManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"

	// ManifestCacheMaxAge mirrors FR-01's six-hour cache window.
	ManifestCacheMaxAge = 6 * time.Hour
)

var retryBackoff = []time.Duration{time.Second, 3 * time.Second}

// FetchManifest returns the version manifest. A fresh cache is used unless
// refresh is true. If the network fails, a stale cache is returned when
// available.
func FetchManifest(ctx context.Context, client *http.Client, cachePath string, refresh bool) (*Manifest, error) {
	return FetchManifestFrom(ctx, client, ManifestURL, cachePath, refresh)
}

// FetchManifestFrom fetches a manifest from a specific URL. Callers use this
// to inject a mirror URL without changing the cache or parsing behavior.
func FetchManifestFrom(ctx context.Context, client *http.Client, manifestURL, cachePath string, refresh bool) (*Manifest, error) {
	if manifestURL == "" {
		return nil, fmt.Errorf("manifest URL is empty")
	}
	if !refresh {
		if manifest, err := loadManifestIfFresh(cachePath, ManifestCacheMaxAge); err == nil {
			return manifest, nil
		}
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		manifest, err := fetchManifestOnce(ctx, client, manifestURL)
		if err == nil {
			if cachePath != "" {
				_ = store.WriteJSON(cachePath, manifest)
			}
			return manifest, nil
		}
		lastErr = err
		if attempt < 2 {
			if err := sleepContext(ctx, retryBackoff[attempt]); err != nil {
				return nil, err
			}
		}
	}

	if manifest, err := loadManifestAny(cachePath); err == nil {
		return manifest, nil
	}
	return nil, fmt.Errorf("fetch manifest: %w", lastErr)
}

func fetchManifestOnce(ctx context.Context, client *http.Client, manifestURL string) (*Manifest, error) {
	var manifest Manifest
	if err := fetchJSON(ctx, client, manifestURL, &manifest); err != nil {
		return nil, err
	}
	if len(manifest.Versions) == 0 {
		return nil, fmt.Errorf("manifest contains no versions")
	}
	return &manifest, nil
}

// FetchVersion fetches one version JSON and caches it. A cached file is used
// when present and complete; callers that need freshness can remove the cache
// first.
func FetchVersion(ctx context.Context, client *http.Client, url, cachePath string) (*VersionDetail, error) {
	var cached *VersionDetail
	if cachePath != "" {
		if version, err := LoadVersionFile(cachePath); err == nil {
			if !version.HasMissingArgumentValues() {
				return version, nil
			}
			// Older builds wrote Argument.Values as an empty object. Refetch
			// instead of launching without JVM/game arguments.
			cached = version
		}
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		version, err := fetchVersionOnce(ctx, client, url)
		if err == nil {
			if cachePath != "" {
				_ = store.WriteJSON(cachePath, version)
			}
			return version, nil
		}
		lastErr = err
		if attempt < 2 {
			if err := sleepContext(ctx, retryBackoff[attempt]); err != nil {
				return nil, err
			}
		}
	}
	if cached != nil {
		// Offline: keep the usable parts of the old cache. Build adds the
		// macOS -XstartOnFirstThread fallback and required game options.
		return cached, nil
	}
	return nil, fmt.Errorf("fetch version %s: %w", url, lastErr)
}

func fetchVersionOnce(ctx context.Context, client *http.Client, url string) (*VersionDetail, error) {
	var version VersionDetail
	if err := fetchJSON(ctx, client, url, &version); err != nil {
		return nil, err
	}
	if version.ID == "" || version.MainClass == "" {
		return nil, fmt.Errorf("version JSON is missing id or mainClass")
	}
	return &version, nil
}

func fetchJSON(ctx context.Context, client *http.Client, url string, target any) error {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MC-Launcher/0.0.1 (macOS; offline launcher)")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d", url, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		return fmt.Errorf("decode %s: %w", url, err)
	}
	return nil
}

func loadManifestIfFresh(path string, maxAge time.Duration) (*Manifest, error) {
	if path == "" {
		return nil, os.ErrNotExist
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if time.Since(info.ModTime()) > maxAge {
		return nil, fmt.Errorf("manifest cache is stale")
	}
	return loadManifestAny(path)
}

func loadManifestAny(path string) (*Manifest, error) {
	if path == "" {
		return nil, os.ErrNotExist
	}
	var manifest Manifest
	if err := store.ReadJSON(path, &manifest); err != nil {
		return nil, err
	}
	if len(manifest.Versions) == 0 {
		return nil, fmt.Errorf("manifest cache is empty")
	}
	return &manifest, nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// VersionCachePath returns ~/.minecraft/versions/<id>/<id>.json.
func VersionCachePath(minecraftDir, id string) string {
	return filepath.Join(minecraftDir, "versions", id, id+".json")
}
