package launch

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"mc-launcher/internal/meta"
)

// ExtractNatives unpacks native jars into nativesDir, honoring extract.exclude.
// It writes to a temporary sibling directory and replaces the target only after
// all entries succeed.
func ExtractNatives(libraries []meta.ResolvedLibrary, librariesDir, nativesDir string) error {
	if nativesDir == "" {
		return fmt.Errorf("natives directory is empty")
	}
	if err := os.MkdirAll(filepath.Dir(nativesDir), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(nativesDir), ".natives-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	for _, lib := range libraries {
		if !lib.Native || lib.NativeArtifact == nil {
			continue
		}
		jar, err := lib.NativePath(librariesDir)
		if err != nil {
			return err
		}
		if err := extractJar(jar, tmp, lib.Extract); err != nil {
			return fmt.Errorf("%s: %w", lib.Name, err)
		}
	}
	if err := os.RemoveAll(nativesDir); err != nil {
		return err
	}
	return os.Rename(tmp, nativesDir)
}

func extractJar(jarPath, dst string, extract *meta.Extract) error {
	reader, err := zip.OpenReader(jarPath)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, file := range reader.File {
		name := filepath.ToSlash(file.Name)
		if file.FileInfo().IsDir() || strings.HasPrefix(name, "META-INF/") {
			continue
		}
		if excluded(name, extract) {
			continue
		}
		target, err := safeNativePath(dst, name)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		src, err := file.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = src.Close()
			return err
		}
		_, copyErr := io.Copy(out, src)
		closeErr := out.Close()
		srcErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if srcErr != nil {
			return srcErr
		}
	}
	return nil
}

func excluded(name string, extract *meta.Extract) bool {
	if extract == nil {
		return false
	}
	for _, prefix := range extract.Exclude {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func safeNativePath(root, name string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(name))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe native path %q", name)
	}
	return filepath.Join(root, clean), nil
}
