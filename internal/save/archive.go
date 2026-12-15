package save

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ExportWorld writes one world directory as a zip rooted at its directory name.
func ExportWorld(worldDir, dest string) error {
	if _, err := os.Stat(filepath.Join(worldDir, "level.dat")); err != nil {
		return fmt.Errorf("世界缺少 level.dat")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	base := filepath.Base(worldDir)
	walkErr := filepath.Walk(worldDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(worldDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." || rel == "session.lock" {
			return nil
		}
		name := base + "/" + rel
		if info.IsDir() {
			_, err := zw.Create(name + "/")
			return err
		}
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, src)
		closeErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	closeZip := zw.Close()
	closeFile := f.Close()
	if walkErr != nil || closeZip != nil || closeFile != nil {
		_ = os.Remove(tmp)
		if walkErr != nil {
			return walkErr
		}
		if closeZip != nil {
			return closeZip
		}
		return closeFile
	}
	return os.Rename(tmp, dest)
}

// ImportWorld extracts a zip into savesDir, rejecting zip-slip and missing level.dat.
func ImportWorld(zipPath, savesDir string) (string, error) {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	root, err := zipRoot(reader.File)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(savesDir, 0o755); err != nil {
		return "", err
	}
	base := strings.TrimSuffix(filepath.Base(zipPath), filepath.Ext(zipPath))
	base = sanitizeName(base)
	if base == "" {
		base = "Imported"
	}
	target := filepath.Join(savesDir, base)
	for i := 2; ; i++ {
		if _, err := os.Stat(target); os.IsNotExist(err) {
			break
		}
		target = filepath.Join(savesDir, fmt.Sprintf("%s-%d", base, i))
	}
	tmp, err := os.MkdirTemp(savesDir, ".import-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	hasLevel := false
	for _, file := range reader.File {
		name := strings.TrimPrefix(filepath.ToSlash(file.Name), "/")
		if root != "" {
			if name == root {
				continue
			}
			if !strings.HasPrefix(name, root+"/") {
				continue
			}
			name = strings.TrimPrefix(name, root+"/")
		}
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		targetPath, err := safeJoin(tmp, name)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return "", err
		}
		src, err := file.Open()
		if err != nil {
			return "", err
		}
		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = src.Close()
			return "", err
		}
		_, copyErr := io.Copy(out, src)
		closeErr := out.Close()
		srcErr := src.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if srcErr != nil {
			return "", srcErr
		}
		if name == "level.dat" {
			hasLevel = true
		}
	}
	if !hasLevel {
		return "", fmt.Errorf("zip 中没有 level.dat")
	}
	if err := os.Rename(tmp, target); err != nil {
		return "", err
	}
	return target, nil
}

func zipRoot(files []*zip.File) (string, error) {
	if len(files) == 0 {
		return "", fmt.Errorf("zip 为空")
	}
	for _, file := range files {
		name := strings.TrimPrefix(filepath.ToSlash(file.Name), "/")
		if name == "level.dat" {
			return "", nil
		}
	}
	first := strings.TrimPrefix(filepath.ToSlash(files[0].Name), "/")
	if index := strings.IndexByte(first, '/'); index > 0 {
		return first[:index], nil
	}
	return "", nil
}

func sanitizeName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return '_'
		default:
			return r
		}
	}, name)
	return name
}
