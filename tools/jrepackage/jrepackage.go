// Command jrepackage builds an OSS-style Java runtime package from Mojang's
// official java-runtime manifest. It keeps symlinks, executable bits, and the
// jre.bundle/... layout required by the launcher.
package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mc-launcher/internal/store"
)

const (
	// DefaultAllJSONURL is the current official component manifest index.
	DefaultAllJSONURL = "https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"

	DefaultComponent     = "java-runtime-gamma"
	DefaultPlatform      = "mac-os"
	DefaultPlatformLabel = "macos-x86_64"
	DefaultBaseURL       = "http://127.0.0.1:8090"
)

type allJSON map[string]map[string][]component

type component struct {
	Manifest struct {
		URL  string `json:"url"`
		SHA1 string `json:"sha1"`
		Size int64  `json:"size"`
	} `json:"manifest"`
	Version struct {
		Name     string `json:"name"`
		Released string `json:"released"`
	} `json:"version"`
}

type manifest struct {
	Files map[string]fileEntry `json:"files"`
}

type fileEntry struct {
	Type       string `json:"type"`
	Executable bool   `json:"executable"`
	Target     string `json:"target"`
	Downloads  struct {
		Raw  *rawFile `json:"raw"`
		LZMA *rawFile `json:"lzma"`
	} `json:"downloads"`
}

type rawFile struct {
	URL  string `json:"url"`
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
}

type index struct {
	Schema   int       `json:"schema"`
	Runtimes []runtime `json:"runtimes"`
}

type runtime struct {
	Component    string  `json:"component"`
	MajorVersion int     `json:"majorVersion"`
	Platform     string  `json:"platform"`
	Version      string  `json:"version"`
	Archive      archive `json:"archive"`
	JavaBin      string  `json:"javaBin"`
	SymlinkCount int     `json:"symlinkCount"`
	Entries      int     `json:"entries"`
}

type archive struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Options controls one packaging run.
type Options struct {
	AllJSONURL    string
	Component     string
	Platform      string
	PlatformLabel string
	OutDir        string
	BaseURL       string
	MajorVersion  int
	Client        *http.Client
	Log           io.Writer
}

// Result describes the produced package.
type Result struct {
	IndexPath    string
	TarPath      string
	Component    string
	Platform     string
	Version      string
	MajorVersion int
	SymlinkCount int
	Entries      int
	SHA256       string
	Size         int64
}

// Package downloads one official JRE component and writes
// <out>/<component>/<platform>.tar.gz plus <out>/index.json.
func Package(ctx context.Context, opts Options) (Result, error) {
	if opts.AllJSONURL == "" {
		opts.AllJSONURL = DefaultAllJSONURL
	}
	if opts.Component == "" {
		opts.Component = DefaultComponent
	}
	if opts.Platform == "" {
		opts.Platform = DefaultPlatform
	}
	if opts.PlatformLabel == "" {
		opts.PlatformLabel = DefaultPlatformLabel
	}
	if opts.OutDir == "" {
		opts.OutDir = filepath.Join("dist", "runtime")
	}
	if opts.BaseURL == "" {
		opts.BaseURL = DefaultBaseURL
	}
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: 0}
	}
	if opts.Log == nil {
		opts.Log = io.Discard
	}

	var all allJSON
	if err := fetchJSON(ctx, opts.Client, opts.AllJSONURL, &all); err != nil {
		return Result{}, fmt.Errorf("fetch all.json: %w", err)
	}
	components := all[opts.Platform][opts.Component]
	if len(components) == 0 {
		return Result{}, fmt.Errorf("component %q not found for platform %q", opts.Component, opts.Platform)
	}
	component := components[0]
	if component.Manifest.URL == "" {
		return Result{}, fmt.Errorf("component %q has no manifest URL", opts.Component)
	}

	var mf manifest
	if err := fetchJSON(ctx, opts.Client, component.Manifest.URL, &mf); err != nil {
		return Result{}, fmt.Errorf("fetch manifest: %w", err)
	}
	if len(mf.Files) == 0 {
		return Result{}, fmt.Errorf("manifest contains no files")
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create out dir: %w", err)
	}

	work, err := os.MkdirTemp(opts.OutDir, ".jre-package-*")
	if err != nil {
		return Result{}, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	keys := make([]string, 0, len(mf.Files))
	for rel := range mf.Files {
		keys = append(keys, rel)
	}
	sort.Strings(keys)

	links := map[string]string{}
	for _, rel := range keys {
		entry := mf.Files[rel]
		dst, err := safeJoin(work, rel)
		if err != nil {
			return Result{}, err
		}
		switch entry.Type {
		case "directory":
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return Result{}, fmt.Errorf("mkdir %s: %w", rel, err)
			}
		case "file":
			if entry.Downloads.Raw == nil || entry.Downloads.Raw.URL == "" {
				return Result{}, fmt.Errorf("file %s has no raw download", rel)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return Result{}, fmt.Errorf("mkdir parent of %s: %w", rel, err)
			}
			if err := downloadRaw(ctx, opts.Client, entry.Downloads.Raw, dst, entry.Executable); err != nil {
				return Result{}, fmt.Errorf("download %s: %w", rel, err)
			}
			fmt.Fprintf(opts.Log, "  file  %s\n", rel)
		case "link":
			links[rel] = entry.Target
		default:
			return Result{}, fmt.Errorf("unsupported file type %q for %s", entry.Type, rel)
		}
	}

	linkKeys := make([]string, 0, len(links))
	for rel := range links {
		linkKeys = append(linkKeys, rel)
	}
	sort.Strings(linkKeys)
	for _, rel := range linkKeys {
		dst, err := safeJoin(work, rel)
		if err != nil {
			return Result{}, err
		}
		target := links[rel]
		if err := validateLink(work, dst, target); err != nil {
			return Result{}, fmt.Errorf("link %s: %w", rel, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return Result{}, fmt.Errorf("mkdir parent of link %s: %w", rel, err)
		}
		if err := os.Symlink(target, dst); err != nil {
			return Result{}, fmt.Errorf("symlink %s: %w", rel, err)
		}
	}

	tarPath := filepath.Join(opts.OutDir, opts.Component, opts.PlatformLabel+".tar.gz")
	if err := os.MkdirAll(filepath.Dir(tarPath), 0o755); err != nil {
		return Result{}, fmt.Errorf("create package dir: %w", err)
	}
	if err := createTarGz(work, tarPath); err != nil {
		return Result{}, err
	}
	size, sha, err := fileSHA256(tarPath)
	if err != nil {
		return Result{}, err
	}

	major := opts.MajorVersion
	if major == 0 {
		major = majorVersionFor(opts.Component)
	}
	idxPath := filepath.Join(opts.OutDir, "index.json")
	if err := upsertIndex(idxPath, runtime{
		Component:    opts.Component,
		MajorVersion: major,
		Platform:     opts.PlatformLabel,
		Version:      component.Version.Name,
		Archive: archive{
			URL:    strings.TrimRight(opts.BaseURL, "/") + "/" + opts.Component + "/" + opts.PlatformLabel + ".tar.gz",
			Size:   size,
			SHA256: sha,
		},
		JavaBin:      "jre.bundle/Contents/Home/bin/java",
		SymlinkCount: len(links),
		Entries:      len(mf.Files),
	}); err != nil {
		return Result{}, err
	}

	return Result{
		IndexPath:    idxPath,
		TarPath:      tarPath,
		Component:    opts.Component,
		Platform:     opts.PlatformLabel,
		Version:      component.Version.Name,
		MajorVersion: major,
		SymlinkCount: len(links),
		Entries:      len(mf.Files),
		SHA256:       sha,
		Size:         size,
	}, nil
}

func fetchJSON(ctx context.Context, client *http.Client, url string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MC-Launcher-jrepackage/0.1")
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

func downloadRaw(ctx context.Context, client *http.Client, raw *rawFile, dst string, executable bool) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		err := downloadRawOnce(ctx, client, raw, dst, executable)
		if err == nil {
			return nil
		}
		lastErr = err
	}
	return lastErr
}

func downloadRawOnce(ctx context.Context, client *http.Client, raw *rawFile, dst string, executable bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MC-Launcher-jrepackage/0.1")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d", raw.URL, resp.StatusCode)
	}
	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	hasher := sha1.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return closeErr
	}
	if raw.Size > 0 && written != raw.Size {
		_ = os.Remove(part)
		return fmt.Errorf("size mismatch: got %d, want %d", written, raw.Size)
	}
	if raw.SHA1 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, raw.SHA1) {
			_ = os.Remove(part)
			return fmt.Errorf("sha1 mismatch: got %s, want %s", got, raw.SHA1)
		}
	}
	mode := os.FileMode(0o644)
	if executable {
		mode = 0o755
	}
	if err := os.Chmod(part, mode); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, dst)
}

func createTarGz(root, dst string) error {
	f, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	walkErr := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			return tw.WriteHeader(&tar.Header{
				Name:     rel + "/",
				Mode:     int64(info.Mode().Perm()),
				Typeflag: tar.TypeDir,
				ModTime:  info.ModTime(),
			})
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return tw.WriteHeader(&tar.Header{
				Name:     rel,
				Mode:     0o777,
				Typeflag: tar.TypeSymlink,
				Linkname: target,
				ModTime:  info.ModTime(),
			})
		}
		if err := tw.WriteHeader(&tar.Header{
			Name:     rel,
			Mode:     int64(info.Mode().Perm()),
			Size:     info.Size(),
			Typeflag: tar.TypeReg,
			ModTime:  info.ModTime(),
		}); err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, src)
		closeErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	closeTarErr := tw.Close()
	closeGzErr := gz.Close()
	closeFileErr := f.Close()
	if walkErr != nil {
		return walkErr
	}
	if closeTarErr != nil {
		return closeTarErr
	}
	if closeGzErr != nil {
		return closeGzErr
	}
	return closeFileErr
}

func fileSHA256(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

func upsertIndex(path string, rt runtime) error {
	var idx index
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &idx)
	}
	if idx.Schema == 0 {
		idx.Schema = 1
	}
	replaced := false
	for i := range idx.Runtimes {
		if idx.Runtimes[i].Component == rt.Component && idx.Runtimes[i].Platform == rt.Platform {
			idx.Runtimes[i] = rt
			replaced = true
			break
		}
	}
	if !replaced {
		idx.Runtimes = append(idx.Runtimes, rt)
	}
	sort.Slice(idx.Runtimes, func(i, j int) bool {
		if idx.Runtimes[i].Component == idx.Runtimes[j].Component {
			return idx.Runtimes[i].Platform < idx.Runtimes[j].Platform
		}
		return idx.Runtimes[i].Component < idx.Runtimes[j].Component
	})
	return store.WriteJSON(path, idx)
}

func majorVersionFor(component string) int {
	switch component {
	case "jre-legacy":
		return 8
	case "java-runtime-alpha":
		return 16
	case "java-runtime-beta", "java-runtime-gamma":
		return 17
	case "java-runtime-delta":
		return 21
	case "java-runtime-epsilon":
		return 25
	default:
		return 0
	}
}

func safeJoin(root, rel string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe path %q", rel)
	}
	dst := filepath.Join(root, clean)
	if !isWithin(root, dst) {
		return "", fmt.Errorf("path %q escapes package root", rel)
	}
	return dst, nil
}

func validateLink(root, dst, target string) error {
	if target == "" {
		return fmt.Errorf("empty link target")
	}
	if filepath.IsAbs(target) {
		return fmt.Errorf("absolute link target %q", target)
	}
	resolved := filepath.Join(filepath.Dir(dst), filepath.FromSlash(target))
	if !isWithin(root, resolved) {
		return fmt.Errorf("link target %q escapes package root", target)
	}
	return nil
}

func isWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
