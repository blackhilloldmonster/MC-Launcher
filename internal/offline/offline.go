// Package offline scans and imports local Minecraft resources without network
// access. Directory and ZIP sources are supported; ZIP contents are extracted
// into the staging directory before the same validation and atomic import path.
package offline

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mc-launcher/internal/download"
	"mc-launcher/internal/meta"
	"mc-launcher/internal/store"
)

type Mode string

const (
	ModeDirectory Mode = "directory"
	ModeZip       Mode = "zip"
)

type FileKind string

const (
	KindAsset      FileKind = "asset"
	KindLibrary    FileKind = "library"
	KindVersion    FileKind = "version"
	KindLogging    FileKind = "logging"
	KindAssetIndex FileKind = "asset_index"
	KindClient     FileKind = "client"
)

type FileStatus string

const (
	StatusCopy        FileStatus = "copy"
	StatusSkipValid   FileStatus = "skip_valid"
	StatusSkipInvalid FileStatus = "skip_invalid"
	StatusMissing     FileStatus = "missing"
	StatusInvalid     FileStatus = "invalid"
	StatusUnsafe      FileStatus = "unsafe"
)

type ScanOptions struct {
	SourcePath  string
	TargetRoot  string
	StagingRoot string
	Mode        Mode
	Versions    []string
	MaxFiles    int
	MaxBytes    int64
	MaxFileSize int64
	Progress    func(ScanProgress)
}

// ScanProgress is reported while hashing and comparing files.
type ScanProgress struct {
	Stage   string
	Done    int
	Total   int
	Current string
}

type FileEntry struct {
	RelPath    string     `json:"relPath"`
	SourcePath string     `json:"sourcePath"`
	TargetPath string     `json:"targetPath"`
	Size       int64      `json:"size"`
	SHA1       string     `json:"sha1,omitempty"`
	SHA256     string     `json:"sha256,omitempty"`
	Kind       FileKind   `json:"kind"`
	Status     FileStatus `json:"status"`
	Reason     string     `json:"reason,omitempty"`
}

type Counts struct {
	Total       int `json:"total"`
	Copy        int `json:"copy"`
	SkipValid   int `json:"skipValid"`
	SkipInvalid int `json:"skipInvalid"`
	Missing     int `json:"missing"`
	Invalid     int `json:"invalid"`
}

type ScanResult struct {
	ScanID        string      `json:"scanId"`
	SourcePath    string      `json:"sourcePath"`
	TargetRoot    string      `json:"targetRoot"`
	StagingDir    string      `json:"stagingDir"`
	Mode          Mode        `json:"mode"`
	Versions      []string    `json:"versions"`
	Files         []FileEntry `json:"files"`
	Counts        Counts      `json:"counts"`
	Bytes         int64       `json:"bytes"`
	RequiredBytes int64       `json:"requiredBytes"`
	Warnings      []string    `json:"warnings,omitempty"`
	Errors        []string    `json:"errors,omitempty"`
}

type ImportPolicy struct {
	OverwriteInvalid bool `json:"overwriteInvalid"`
}

type ImportProgress struct {
	Stage      string
	Done       int
	Total      int
	BytesDone  int64
	BytesTotal int64
	Current    string
}

type ImportReport struct {
	Copied     int      `json:"copied"`
	Skipped    int      `json:"skipped"`
	Replaced   int      `json:"replaced"`
	Missing    int      `json:"missing"`
	Invalid    int      `json:"invalid"`
	Bytes      int64    `json:"bytes"`
	Errors     []string `json:"errors,omitempty"`
	ReportPath string   `json:"reportPath"`
}

// Scan reads a local .minecraft directory or ZIP and builds a read-only import
// plan. It does not write into TargetRoot.
func Scan(ctx context.Context, opts ScanOptions) (*ScanResult, error) {
	if opts.Mode == "" {
		opts.Mode = ModeDirectory
	}
	if opts.Mode != ModeDirectory && opts.Mode != ModeZip {
		return nil, fmt.Errorf("unsupported import mode %q", opts.Mode)
	}
	source, err := filepath.Abs(opts.SourcePath)
	if err != nil {
		return nil, err
	}
	target, err := filepath.Abs(opts.TargetRoot)
	if err != nil {
		return nil, err
	}
	if source == "" || target == "" {
		return nil, fmt.Errorf("source and target roots are required")
	}
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("target must not be a symlink")
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("target must be a directory")
		}
	}
	if opts.StagingRoot == "" {
		return nil, fmt.Errorf("staging root is required")
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = 50000
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = 20 << 30
	}
	if opts.MaxFileSize <= 0 {
		opts.MaxFileSize = 2 << 30
	}

	scanID := newScanID()
	staging := filepath.Join(opts.StagingRoot, scanID)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return nil, err
	}
	result := &ScanResult{
		ScanID: scanID, SourcePath: source, TargetRoot: target, StagingDir: staging,
		Mode: opts.Mode, Versions: append([]string(nil), opts.Versions...),
	}
	sourceRoot := source
	switch opts.Mode {
	case ModeDirectory:
		if info, err := os.Lstat(source); err != nil {
			return nil, fmt.Errorf("source: %w", err)
		} else if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, fmt.Errorf("source must be a regular directory")
		}
	case ModeZip:
		if info, err := os.Lstat(source); err != nil {
			return nil, fmt.Errorf("source: %w", err)
		} else if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("source must be a regular ZIP file")
		}
		sourceRoot = filepath.Join(staging, "source")
		if err := os.MkdirAll(sourceRoot, 0o755); err != nil {
			return nil, err
		}
		if err := extractZip(ctx, source, sourceRoot, opts); err != nil {
			return nil, err
		}
		var manifestVersions []string
		if err := readImportManifest(sourceRoot, &manifestVersions); err != nil {
			return nil, err
		}
		if len(opts.Versions) == 0 {
			result.Versions = manifestVersions
		}
		if len(result.Versions) == 0 {
			result.Warnings = append(result.Warnings, "资源包未包含 mcl-import.json 版本列表，按目录结构扫描")
		}
	}

	versions := opts.Versions
	if len(versions) == 0 {
		versions = result.Versions
	}
	if len(versions) == 0 {
		versions, err = detectVersions(sourceRoot)
		if err != nil {
			return nil, err
		}
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("no versions found in source")
	}
	sort.Strings(versions)
	result.Versions = versions

	for i, versionID := range versions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if opts.Progress != nil {
			opts.Progress(ScanProgress{Stage: "扫描版本", Done: i, Total: len(versions), Current: versionID})
		}
		if err := scanVersion(ctx, sourceRoot, target, versionID, opts, result); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", versionID, err))
		}
	}
	for i := range result.Files {
		entry := &result.Files[i]
		switch entry.Status {
		case StatusCopy, StatusSkipInvalid:
			result.RequiredBytes += entry.Size
		}
	}
	for _, entry := range result.Files {
		result.Counts.Total++
		switch entry.Status {
		case StatusCopy:
			result.Counts.Copy++
		case StatusSkipValid:
			result.Counts.SkipValid++
		case StatusSkipInvalid:
			result.Counts.SkipInvalid++
		case StatusMissing:
			result.Counts.Missing++
		case StatusInvalid, StatusUnsafe:
			result.Counts.Invalid++
		}
	}
	if len(result.Files) == 0 {
		return nil, fmt.Errorf("no importable files found: %s", strings.Join(result.Errors, "; "))
	}
	if err := store.WriteJSON(filepath.Join(staging, "scan.json"), result); err != nil {
		return nil, err
	}
	return result, nil
}

// ImportManifest is the optional mcl-import/v1 descriptor in a resource ZIP.
type ImportManifest struct {
	Schema   string   `json:"schema"`
	Versions []string `json:"versions,omitempty"`
}

func readImportManifest(root string, versions *[]string) error {
	data, err := os.ReadFile(filepath.Join(root, "mcl-import.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var manifest ImportManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("mcl-import.json: %w", err)
	}
	if manifest.Schema != "mcl-import/v1" {
		return fmt.Errorf("mcl-import.json: unsupported schema %q", manifest.Schema)
	}
	if len(manifest.Versions) > 0 {
		cleaned, err := cleanVersionList(manifest.Versions)
		if err != nil {
			return err
		}
		*versions = cleaned
	}
	return nil
}

func cleanVersionList(raw []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		if item == "." || item == ".." || strings.ContainsAny(item, "/\\") || filepath.Base(item) != item {
			return nil, fmt.Errorf("invalid version %q in mcl-import.json", item)
		}
		seen[item] = true
		out = append(out, item)
	}
	return out, nil
}

func extractZip(ctx context.Context, zipPath, dest string, opts ScanOptions) error {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open ZIP: %w", err)
	}
	defer reader.Close()
	var total int64
	files := 0
	for _, file := range reader.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.ToSlash(file.Name)
		if strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "\x00") {
			return fmt.Errorf("unsafe ZIP path %q", file.Name)
		}
		clean := path.Clean(name)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("unsafe ZIP path %q", file.Name)
		}
		target := filepath.Join(dest, filepath.FromSlash(clean))
		rel, err := filepath.Rel(dest, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("unsafe ZIP path %q", file.Name)
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if file.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("ZIP contains a symlink: %s", file.Name)
		}
		if file.UncompressedSize64 > uint64(opts.MaxFileSize) {
			return fmt.Errorf("ZIP entry exceeds single-file limit: %s", file.Name)
		}
		files++
		if files > opts.MaxFiles {
			return fmt.Errorf("ZIP contains too many files: limit %d", opts.MaxFiles)
		}
		total += int64(file.UncompressedSize64)
		if total > opts.MaxBytes {
			return fmt.Errorf("ZIP exceeds size limit: %d bytes", opts.MaxBytes)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := extractZipFile(file, target, int64(file.UncompressedSize64)); err != nil {
			return fmt.Errorf("%s: %w", file.Name, err)
		}
	}
	return nil
}

func extractZipFile(file *zip.File, target string, expected int64) error {
	in, err := file.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, io.LimitReader(in, expected+1))
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written != expected {
		return fmt.Errorf("uncompressed size mismatch: got %d, want %d", written, expected)
	}
	return nil
}

func scanVersion(ctx context.Context, source, target, versionID string, opts ScanOptions, result *ScanResult) error {
	versionsRoot := filepath.Join(source, "versions")
	version, err := meta.LoadVersionDir(versionsRoot, versionID)
	if err != nil {
		return err
	}
	versionJSON := filepath.Join(versionsRoot, versionID, versionID+".json")
	if _, err := os.Stat(versionJSON); err != nil {
		versionJSON = filepath.Join(versionsRoot, versionID+".json")
	}
	if err := addEntry(result, source, target, versionJSON, KindVersion, "", 0, opts); err != nil {
		return err
	}

	dirs := download.Dirs{
		MinecraftDir: source,
		LibrariesDir: filepath.Join(source, "libraries"),
		AssetsDir:    filepath.Join(source, "assets"),
		VersionsDir:  filepath.Join(source, "versions"),
	}
	files, err := download.PlanVersion(version, meta.CurrentEnvironment(), dirs)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := addEntry(result, source, target, file.Path, kindForPath(file.Path), file.SHA1, file.Size, opts); err != nil {
			return err
		}
	}
	if version.AssetIndex != nil {
		indexPath := filepath.Join(source, "assets", "indexes", version.AssetIndex.ID+".json")
		var doc download.AssetIndexDoc
		if err := store.ReadJSON(indexPath, &doc); err != nil {
			return fmt.Errorf("assets index: %w", err)
		}
		assets, err := download.PlanAssets(&doc, filepath.Join(source, "assets"))
		if err != nil {
			return err
		}
		for _, file := range assets {
			if err := addEntry(result, source, target, file.Path, KindAsset, file.SHA1, file.Size, opts); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func addEntry(result *ScanResult, source, target, sourcePath string, kind FileKind, wantSHA1 string, wantSize int64, opts ScanOptions) error {
	rel, err := filepath.Rel(source, sourcePath)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("source path escapes root: %s", sourcePath)
	}
	rel = filepath.ToSlash(rel)
	targetPath := filepath.Join(target, filepath.FromSlash(rel))
	entry := FileEntry{RelPath: rel, SourcePath: sourcePath, TargetPath: targetPath, Kind: kind, SHA1: wantSHA1, Size: wantSize}
	info, err := os.Lstat(sourcePath)
	if err != nil {
		entry.Status = StatusMissing
		entry.Reason = "源文件不存在"
		return appendEntry(result, entry, opts)
	}
	if !info.Mode().IsRegular() {
		entry.Status = StatusUnsafe
		entry.Reason = "不是普通文件"
		return appendEntry(result, entry, opts)
	}
	if info.Size() > opts.MaxFileSize {
		entry.Status = StatusUnsafe
		entry.Reason = "文件超过单文件上限"
		return appendEntry(result, entry, opts)
	}
	entry.Size = info.Size()
	sha1sum, sha256sum, err := fileHashes(sourcePath)
	if err != nil {
		return err
	}
	entry.SHA1 = sha1sum
	entry.SHA256 = sha256sum
	if wantSHA1 != "" && !strings.EqualFold(sha1sum, wantSHA1) {
		entry.Status = StatusInvalid
		entry.Reason = "源文件 SHA-1 与版本清单不一致"
		return appendEntry(result, entry, opts)
	}
	if wantSize > 0 && info.Size() != wantSize {
		entry.Status = StatusInvalid
		entry.Reason = "源文件大小与版本清单不一致"
		return appendEntry(result, entry, opts)
	}
	targetInfo, err := os.Lstat(targetPath)
	if err != nil {
		entry.Status = StatusCopy
	} else if !targetInfo.Mode().IsRegular() {
		entry.Status = StatusUnsafe
		entry.Reason = "目标不是普通文件"
	} else if targetInfo.Size() == info.Size() {
		targetSHA1, _, err := fileHashes(targetPath)
		if err == nil && strings.EqualFold(targetSHA1, sha1sum) {
			entry.Status = StatusSkipValid
		} else {
			entry.Status = StatusSkipInvalid
			entry.Reason = "目标文件校验失败"
		}
	} else {
		entry.Status = StatusSkipInvalid
		entry.Reason = "目标文件大小不一致"
	}
	return appendEntry(result, entry, opts)
}

func appendEntry(result *ScanResult, entry FileEntry, opts ScanOptions) error {
	result.Files = append(result.Files, entry)
	result.Bytes += entry.Size
	if len(result.Files) > opts.MaxFiles {
		return fmt.Errorf("too many files: limit %d", opts.MaxFiles)
	}
	if result.Bytes > opts.MaxBytes {
		return fmt.Errorf("source exceeds size limit: %d bytes", opts.MaxBytes)
	}
	if opts.Progress != nil {
		opts.Progress(ScanProgress{Stage: "校验文件", Done: len(result.Files), Current: entry.RelPath})
	}
	return nil
}

// Import copies the scan plan into TargetRoot with per-file atomic rename.
func Import(ctx context.Context, scan *ScanResult, policy ImportPolicy, progress func(ImportProgress)) (*ImportReport, error) {
	if scan == nil {
		return nil, fmt.Errorf("nil scan result")
	}
	if scan.Mode != ModeDirectory && scan.Mode != ModeZip {
		return nil, fmt.Errorf("unsupported import mode %q", scan.Mode)
	}
	if info, err := os.Lstat(scan.TargetRoot); err != nil {
		return nil, fmt.Errorf("target: %w", err)
	} else if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("target must be a regular directory")
	}
	report := &ImportReport{ReportPath: filepath.Join(scan.StagingDir, "report.json")}
	defer func() {
		_ = store.WriteJSON(report.ReportPath, report)
	}()
	journalPath := filepath.Join(scan.StagingDir, "journal.jsonl")
	journal, err := os.OpenFile(journalPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	defer journal.Close()

	total := scan.Counts.Copy
	if policy.OverwriteInvalid {
		total += scan.Counts.SkipInvalid
	}
	done := 0
	for _, entry := range scan.Files {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if entry.Status == StatusMissing {
			report.Missing++
			continue
		}
		if entry.Status == StatusInvalid || entry.Status == StatusUnsafe {
			report.Invalid++
			continue
		}
		if entry.Status == StatusSkipValid {
			report.Skipped++
			continue
		}
		if entry.Status == StatusSkipInvalid && !policy.OverwriteInvalid {
			report.Skipped++
			continue
		}
		if entry.Status != StatusCopy && entry.Status != StatusSkipInvalid {
			continue
		}
		rel, err := filepath.Rel(scan.TargetRoot, entry.TargetPath)
		if err != nil || strings.HasPrefix(rel, "..") {
			return report, fmt.Errorf("%s: target path escapes root", entry.RelPath)
		}
		if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
			return report, err
		}
		tmp := entry.TargetPath + ".mcl-import-" + scan.ScanID
		if err := copyFile(entry.SourcePath, tmp); err != nil {
			return report, fmt.Errorf("%s: %w", entry.RelPath, err)
		}
		if err := verifyFile(tmp, entry); err != nil {
			_ = os.Remove(tmp)
			return report, fmt.Errorf("%s: %w", entry.RelPath, err)
		}
		replaced := false
		if _, err := os.Stat(entry.TargetPath); err == nil {
			if verifyFile(entry.TargetPath, entry) == nil || !policy.OverwriteInvalid {
				_ = os.Remove(tmp)
				report.Skipped++
				continue
			}
			backup := filepath.Join(scan.StagingDir, "backup", filepath.FromSlash(entry.RelPath))
			if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
				_ = os.Remove(tmp)
				return report, err
			}
			if err := os.Rename(entry.TargetPath, backup); err != nil {
				_ = os.Remove(tmp)
				return report, err
			}
			replaced = true
		}
		if err := os.Rename(tmp, entry.TargetPath); err != nil {
			_ = os.Remove(tmp)
			return report, err
		}
		done++
		report.Bytes += entry.Size
		if replaced {
			report.Replaced++
		} else {
			report.Copied++
		}
		line, _ := json.Marshal(map[string]any{"seq": done, "path": entry.RelPath, "status": "committed", "sha1": entry.SHA1, "replaced": replaced})
		_, _ = journal.Write(append(line, '\n'))
		if progress != nil {
			progress(ImportProgress{Stage: "复制资源", Done: done, Total: total, BytesDone: report.Bytes, BytesTotal: scan.RequiredBytes, Current: entry.RelPath})
		}
	}
	if scan.Mode == ModeZip {
		_ = os.RemoveAll(filepath.Join(scan.StagingDir, "source"))
	}
	return report, nil
}

func verifyFile(path string, entry FileEntry) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if entry.Size > 0 && info.Size() != entry.Size {
		return fmt.Errorf("size mismatch")
	}
	sha1sum, sha256sum, err := fileHashes(path)
	if err != nil {
		return err
	}
	if entry.SHA1 != "" && !strings.EqualFold(sha1sum, entry.SHA1) {
		return fmt.Errorf("sha1 mismatch")
	}
	if entry.SHA256 != "" && !strings.EqualFold(sha256sum, entry.SHA256) {
		return fmt.Errorf("sha256 mismatch")
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	return nil
}

func fileHashes(path string) (string, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	h1, h256 := sha1.New(), sha256.New()
	if _, err := io.Copy(io.MultiWriter(h1, h256), f); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(h1.Sum(nil)), hex.EncodeToString(h256.Sum(nil)), nil
}

func detectVersions(source string) ([]string, error) {
	root := filepath.Join(source, "versions")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("versions: %w", err)
	}
	var out []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, entry.Name(), entry.Name()+".json")); err == nil {
			out = append(out, entry.Name())
		}
	}
	return out, nil
}

func kindForPath(path string) FileKind {
	p := filepath.ToSlash(path)
	switch {
	case strings.Contains(p, "/libraries/"):
		return KindLibrary
	case strings.Contains(p, "/assets/objects/"):
		return KindAsset
	case strings.Contains(p, "/assets/indexes/"):
		return KindAssetIndex
	case strings.Contains(p, "/assets/log_configs/"):
		return KindLogging
	case strings.HasSuffix(p, "/client.jar") || strings.Contains(p, "/versions/"):
		return KindClient
	default:
		return KindVersion
	}
}

func newScanID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "imp-" + time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}
