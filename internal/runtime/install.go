package runtime

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"mc-launcher/internal/download"
)

// InstallOptions controls one runtime installation.
type InstallOptions struct {
	Runtime    Runtime
	Root       string
	Downloader *download.Downloader
}

// Install downloads and extracts a runtime package, validating symlinks,
// entries, and bin/java before atomically replacing the target directory.
func Install(ctx context.Context, opts InstallOptions) (string, error) {
	if opts.Runtime.Component == "" {
		return "", fmt.Errorf("runtime component is empty")
	}
	platform := opts.Runtime.Platform
	if platform == "" {
		platform = "macos-x86_64"
	}
	if opts.Root == "" {
		return "", fmt.Errorf("runtime root is empty")
	}
	javaBin := opts.Runtime.JavaBin
	if javaBin == "" {
		javaBin = "jre.bundle/Contents/Home/bin/java"
	}
	target := filepath.Join(opts.Root, opts.Runtime.Component, platform)
	if IsExecutable(filepath.Join(target, filepath.FromSlash(javaBin))) {
		return target, nil
	}
	if opts.Runtime.Archive.URL == "" {
		return "", fmt.Errorf("runtime archive URL is empty")
	}
	if err := os.MkdirAll(opts.Root, 0o755); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(opts.Root, ".runtime-install-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(work) }()

	archivePath := filepath.Join(work, "archive.tar.gz")
	dl := opts.Downloader
	if dl == nil {
		dl = download.New(nil)
	}
	if err := dl.Download(ctx, []download.File{{
		URL:    opts.Runtime.Archive.URL,
		Path:   archivePath,
		SHA256: opts.Runtime.Archive.SHA256,
		Size:   opts.Runtime.Archive.Size,
	}}); err != nil {
		return "", fmt.Errorf("download runtime archive: %w", err)
	}

	payload := filepath.Join(work, "payload")
	if err := os.MkdirAll(payload, 0o755); err != nil {
		return "", err
	}
	entries, symlinks, err := extractTarGz(archivePath, payload)
	if err != nil {
		return "", err
	}
	if !IsExecutable(filepath.Join(payload, filepath.FromSlash(javaBin))) {
		return "", fmt.Errorf("%s is missing or not executable", javaBin)
	}
	if opts.Runtime.SymlinkCount > 0 && symlinks != opts.Runtime.SymlinkCount {
		return "", fmt.Errorf("symlink count = %d, want %d", symlinks, opts.Runtime.SymlinkCount)
	}
	if opts.Runtime.Entries > 0 && entries != opts.Runtime.Entries {
		return "", fmt.Errorf("entry count = %d, want %d", entries, opts.Runtime.Entries)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(target); err == nil {
		if err := os.RemoveAll(target); err != nil {
			return "", err
		}
	}
	if err := os.Rename(payload, target); err != nil {
		return "", err
	}
	return target, nil
}

func extractTarGz(archivePath, root string) (int, int, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, 0, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	entries, symlinks := 0, 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return entries, symlinks, err
		}
		dst, err := safeJoin(root, hdr.Name)
		if err != nil {
			return entries, symlinks, err
		}
		if hdr.Name == "" || hdr.Name == "." {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return entries, symlinks, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return entries, symlinks, err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return entries, symlinks, err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return entries, symlinks, copyErr
			}
			if closeErr != nil {
				return entries, symlinks, closeErr
			}
			if err := os.Chmod(dst, mode); err != nil {
				return entries, symlinks, err
			}
		case tar.TypeSymlink:
			if err := validateLink(root, dst, hdr.Linkname); err != nil {
				return entries, symlinks, err
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return entries, symlinks, err
			}
			if err := os.Symlink(hdr.Linkname, dst); err != nil {
				return entries, symlinks, err
			}
			symlinks++
		default:
			continue
		}
		entries++
	}
	return entries, symlinks, nil
}

func safeJoin(root, rel string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe tar path %q", rel)
	}
	dst := filepath.Join(root, clean)
	if !isWithin(root, dst) {
		return "", fmt.Errorf("tar path %q escapes root", rel)
	}
	return dst, nil
}

func validateLink(root, dst, target string) error {
	if target == "" {
		return fmt.Errorf("empty symlink target")
	}
	if filepath.IsAbs(target) {
		return fmt.Errorf("absolute symlink target %q", target)
	}
	resolved := filepath.Join(filepath.Dir(dst), filepath.FromSlash(target))
	if !isWithin(root, resolved) {
		return fmt.Errorf("symlink target %q escapes root", target)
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
