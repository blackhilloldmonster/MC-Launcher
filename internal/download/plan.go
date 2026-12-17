package download

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mc-launcher/internal/meta"
	"mc-launcher/internal/source"
	"mc-launcher/internal/store"
)

// Dirs describes the shared Minecraft directories.
type Dirs struct {
	MinecraftDir string
	LibrariesDir string
	AssetsDir    string
	VersionsDir  string
}

func (d Dirs) normalized() Dirs {
	if d.MinecraftDir == "" {
		d.MinecraftDir = filepath.Join(os.Getenv("HOME"), ".minecraft")
	}
	if d.LibrariesDir == "" {
		d.LibrariesDir = filepath.Join(d.MinecraftDir, "libraries")
	}
	if d.AssetsDir == "" {
		d.AssetsDir = filepath.Join(d.MinecraftDir, "assets")
	}
	if d.VersionsDir == "" {
		d.VersionsDir = filepath.Join(d.MinecraftDir, "versions")
	}
	return d
}

// AssetIndexDoc is the subset of the assets index used by the downloader.
type AssetIndexDoc struct {
	Objects map[string]AssetObject `json:"objects"`
}

// AssetObject is one content-addressed asset.
type AssetObject struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

const assetBaseURL = "https://resources.download.minecraft.net/"

// PlanVersion builds the file list for the client jar, enabled libraries,
// logging config, and assets index. Asset objects are planned separately with
// PlanAssets after FetchAssetIndex.
func PlanVersion(version *meta.VersionDetail, env meta.Environment, dirs Dirs) ([]File, error) {
	return planVersion(version, env, dirs, nil)
}

// PlanVersionWithResolver applies a source resolver to every planned URL.
// The existing PlanVersion keeps the official URLs for compatibility.
func PlanVersionWithResolver(version *meta.VersionDetail, env meta.Environment, dirs Dirs, resolver source.Resolver) ([]File, error) {
	return planVersion(version, env, dirs, resolver)
}

func planVersion(version *meta.VersionDetail, env meta.Environment, dirs Dirs, resolver source.Resolver) ([]File, error) {
	if version == nil {
		return nil, fmt.Errorf("nil version")
	}
	if version.ID == "" {
		return nil, fmt.Errorf("version id is empty")
	}
	dirs = dirs.normalized()
	files := make([]File, 0, 64)
	seen := map[string]bool{}

	add := func(file File, kind source.Kind) error {
		file.URL, file.FallbackURLs = applyResolver(resolver, kind, file.URL, version.ID)
		if file.Path == "" {
			return fmt.Errorf("empty path for %s", file.URL)
		}
		if seen[file.Path] {
			return nil
		}
		seen[file.Path] = true
		files = append(files, file)
		return nil
	}

	if version.Downloads == nil || version.Downloads.Client.URL == "" {
		return nil, fmt.Errorf("version %s has no client download", version.ID)
	}
	clientJar := filepath.Join(dirs.VersionsDir, version.ID, version.ID+".jar")
	if err := add(File{
		URL:  version.Downloads.Client.URL,
		Path: clientJar,
		SHA1: version.Downloads.Client.SHA1,
		Size: version.Downloads.Client.Size,
	}, source.KindClient); err != nil {
		return nil, err
	}

	libraries, err := meta.EnabledLibraries(version, env)
	if err != nil {
		return nil, err
	}
	for _, lib := range libraries {
		if lib.Artifact != nil {
			path, err := lib.ClasspathPath(dirs.LibrariesDir)
			if err != nil {
				return nil, err
			}
			if err := add(File{
				URL:  lib.Artifact.URL,
				Path: path,
				SHA1: lib.Artifact.SHA1,
				Size: lib.Artifact.Size,
			}, source.KindLibrary); err != nil {
				return nil, err
			}
		}
		if lib.NativeArtifact != nil {
			path, err := lib.NativePath(dirs.LibrariesDir)
			if err != nil {
				return nil, err
			}
			if err := add(File{
				URL:  lib.NativeArtifact.URL,
				Path: path,
				SHA1: lib.NativeArtifact.SHA1,
				Size: lib.NativeArtifact.Size,
			}, source.KindLibrary); err != nil {
				return nil, err
			}
		}
	}

	if version.Logging != nil && version.Logging.Client != nil && version.Logging.Client.File.URL != "" {
		name := filepath.Base(version.Logging.Client.File.URL)
		if name == "" || name == "." {
			name = "client-" + version.ID + ".xml"
		}
		if err := add(File{
			URL:  version.Logging.Client.File.URL,
			Path: filepath.Join(dirs.AssetsDir, "log_configs", name),
			SHA1: version.Logging.Client.File.SHA1,
			Size: version.Logging.Client.File.Size,
		}, source.KindLogging); err != nil {
			return nil, err
		}
	}

	if version.AssetIndex != nil && version.AssetIndex.ID != "" {
		if err := add(File{
			URL:  version.AssetIndex.URL,
			Path: filepath.Join(dirs.AssetsDir, "indexes", version.AssetIndex.ID+".json"),
			SHA1: version.AssetIndex.SHA1,
			Size: version.AssetIndex.Size,
		}, source.KindAssetIndex); err != nil {
			return nil, err
		}
	}

	return files, nil
}

// FetchAssetIndexWithResolver maps the assets index URL through a source
// resolver before fetching. It is the source-aware counterpart of
// FetchAssetIndex.
func FetchAssetIndexWithResolver(ctx context.Context, client *http.Client, idx *meta.AssetIndex, cachePath string, resolver source.Resolver) (*AssetIndexDoc, error) {
	if idx == nil || resolver == nil {
		return FetchAssetIndex(ctx, client, idx, cachePath)
	}
	if cr, ok := resolver.(source.CandidateResolver); ok {
		candidates := cr.Candidates(source.KindAssetIndex, idx.URL, "")
		if len(candidates) == 0 {
			return FetchAssetIndex(ctx, client, idx, cachePath)
		}
		var lastErr error
		for _, candidate := range candidates {
			copy := *idx
			copy.URL = candidate.URL
			doc, err := FetchAssetIndex(ctx, client, &copy, cachePath)
			if err == nil {
				return doc, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
	copy := *idx
	if rewritten, ok := resolver.Resolve(source.KindAssetIndex, idx.URL, ""); ok {
		copy.URL = rewritten
	}
	return FetchAssetIndex(ctx, client, &copy, cachePath)
}

// FetchAssetIndex downloads and caches an assets index, returning its objects.
func FetchAssetIndex(ctx context.Context, client *http.Client, idx *meta.AssetIndex, cachePath string) (*AssetIndexDoc, error) {
	if cachePath != "" {
		if data, err := os.ReadFile(cachePath); err == nil {
			var doc AssetIndexDoc
			if err := json.Unmarshal(data, &doc); err == nil && len(doc.Objects) > 0 {
				return &doc, nil
			}
		}
	}
	if idx == nil || idx.URL == "" {
		return nil, fmt.Errorf("assets index URL is empty")
	}
	if client == nil {
		client = NewHTTPClient()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, idx.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MC-Launcher/0.0.1 (macOS; offline launcher)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d", idx.URL, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var doc AssetIndexDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode assets index: %w", err)
	}
	if len(doc.Objects) == 0 {
		return nil, fmt.Errorf("assets index contains no objects")
	}
	if cachePath != "" {
		if err := store.WriteFileAtomic(cachePath, data, 0o644); err != nil {
			return nil, err
		}
	}
	return &doc, nil
}

// PlanAssets builds content-addressed asset download entries. Existing files
// with the expected size are skipped without re-hashing (FR-06).
func PlanAssets(doc *AssetIndexDoc, assetsDir string) ([]File, error) {
	return planAssets(doc, assetsDir, nil)
}

// PlanAssetsWithResolver applies a source resolver to asset object URLs.
func PlanAssetsWithResolver(doc *AssetIndexDoc, assetsDir string, resolver source.Resolver) ([]File, error) {
	return planAssets(doc, assetsDir, resolver)
}

func planAssets(doc *AssetIndexDoc, assetsDir string, resolver source.Resolver) ([]File, error) {
	if doc == nil {
		return nil, fmt.Errorf("nil assets index")
	}
	if assetsDir == "" {
		assetsDir = filepath.Join(os.Getenv("HOME"), ".minecraft", "assets")
	}
	keys := make([]string, 0, len(doc.Objects))
	for name := range doc.Objects {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	files := make([]File, 0, len(keys))
	seen := map[string]bool{}
	for _, name := range keys {
		object := doc.Objects[name]
		hash := strings.ToLower(strings.TrimSpace(object.Hash))
		if len(hash) < 2 {
			return nil, fmt.Errorf("asset %q has invalid hash %q", name, object.Hash)
		}
		path := filepath.Join(assetsDir, "objects", hash[:2], hash)
		if seen[path] {
			continue
		}
		seen[path] = true
		url := assetBaseURL + hash[:2] + "/" + hash
		fallbacks := []string(nil)
		url, fallbacks = applyResolver(resolver, source.KindAsset, url, "")
		files = append(files, File{
			URL:                 url,
			FallbackURLs:        fallbacks,
			Path:                path,
			SHA1:                hash,
			Size:                object.Size,
			SkipHashOnSizeMatch: true,
		})
	}
	return files, nil
}

func applyResolver(resolver source.Resolver, kind source.Kind, rawURL, versionID string) (string, []string) {
	if resolver == nil {
		return rawURL, nil
	}
	if cr, ok := resolver.(source.CandidateResolver); ok {
		candidates := cr.Candidates(kind, rawURL, versionID)
		if len(candidates) == 0 {
			return rawURL, nil
		}
		fallbacks := make([]string, 0, len(candidates)-1)
		for _, candidate := range candidates[1:] {
			fallbacks = append(fallbacks, candidate.URL)
		}
		return candidates[0].URL, fallbacks
	}
	if rewritten, ok := resolver.Resolve(kind, rawURL, versionID); ok {
		return rewritten, nil
	}
	return rawURL, nil
}
