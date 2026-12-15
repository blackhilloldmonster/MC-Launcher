package save

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Backup is one saves archive plus its sidecar metadata.
type Backup struct {
	Path      string    `json:"-"`
	Kind      string    `json:"kind"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"createdAt"`
	SizeBytes int64     `json:"sizeBytes"`
	SHA256    string    `json:"sha256"`
}

// CreateBackup archives savesDir into backupsDir and writes a JSON sidecar.
func CreateBackup(savesDir, backupsDir, kind, note string) (*Backup, error) {
	if _, err := os.Stat(savesDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(backupsDir, 0o755); err != nil {
		return nil, err
	}
	if kind == "" {
		kind = "manual"
	}
	base := time.Now().Format("20060102-150405") + "_" + kind
	name := base + ".tar.gz"
	for i := 1; ; i++ {
		if _, err := os.Stat(filepath.Join(backupsDir, name)); os.IsNotExist(err) {
			break
		}
		name = fmt.Sprintf("%s-%d.tar.gz", base, i)
	}
	target := filepath.Join(backupsDir, name)
	tmp := target + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	hasher := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(f, hasher))
	tw := tar.NewWriter(gz)
	walkErr := filepath.Walk(savesDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(savesDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." || rel == "session.lock" {
			return nil
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = rel
		if info.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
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
	closeTar := tw.Close()
	closeGz := gz.Close()
	closeFile := f.Close()
	if walkErr != nil || closeTar != nil || closeGz != nil || closeFile != nil {
		_ = os.Remove(tmp)
		if walkErr != nil {
			return nil, walkErr
		}
		if closeTar != nil {
			return nil, closeTar
		}
		if closeGz != nil {
			return nil, closeGz
		}
		return nil, closeFile
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	backup := &Backup{Path: target, Kind: kind, Note: note, CreatedAt: time.Now(), SizeBytes: info.Size(), SHA256: hex.EncodeToString(hasher.Sum(nil))}
	if err := writeBackupMeta(target, backup); err != nil {
		return nil, err
	}
	return backup, nil
}

// ListBackups returns backups newest first.
func ListBackups(backupsDir string) ([]Backup, error) {
	entries, err := os.ReadDir(backupsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Backup{}, nil
		}
		return nil, err
	}
	var out []Backup
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tar.gz") {
			continue
		}
		path := filepath.Join(backupsDir, entry.Name())
		backup := Backup{Path: path, CreatedAt: entryTime(path)}
		if data, err := os.ReadFile(path + ".json"); err == nil {
			_ = json.Unmarshal(data, &backup)
			backup.Path = path
		}
		if backup.Kind == "" {
			backup.Kind = "manual"
		}
		out = append(out, backup)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// PruneAuto keeps the newest keep auto backups and removes older ones.
func PruneAuto(backupsDir string, keep int) error {
	if keep <= 0 {
		return nil
	}
	backups, err := ListBackups(backupsDir)
	if err != nil {
		return err
	}
	count := 0
	for _, backup := range backups {
		if backup.Kind != "auto" {
			continue
		}
		count++
		if count <= keep {
			continue
		}
		_ = os.Remove(backup.Path)
		_ = os.Remove(backup.Path + ".json")
	}
	return nil
}

type restoreMarker struct {
	Saves string `json:"saves"`
	Old   string `json:"old"`
}

// RecoverRestore rolls back an interrupted restore if saves/ is missing.
func RecoverRestore(savesDir, backupsDir string) error {
	markers, _ := filepath.Glob(filepath.Join(backupsDir, ".restore-*.json"))
	for _, markerPath := range markers {
		data, err := os.ReadFile(markerPath)
		if err != nil {
			continue
		}
		var marker restoreMarker
		if json.Unmarshal(data, &marker) != nil || marker.Old == "" {
			_ = os.Remove(markerPath)
			continue
		}
		if _, err := os.Stat(marker.Saves); err == nil {
			_ = os.Remove(markerPath)
			continue
		}
		if _, err := os.Stat(marker.Old); err == nil {
			if err := os.Rename(marker.Old, marker.Saves); err != nil {
				return err
			}
		}
		_ = os.Remove(markerPath)
	}
	return nil
}

// Restore creates a before_restore backup, extracts to a temp dir, and swaps saves.
func Restore(backupPath, savesDir, backupsDir string) error {
	if _, err := os.Stat(backupPath); err != nil {
		return err
	}
	if _, err := CreateBackup(savesDir, backupsDir, "before_restore", "恢复前自动备份"); err != nil && !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(savesDir), ".restore-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := extractTarGz(backupPath, tmp); err != nil {
		return err
	}
	if !hasLevelDat(tmp) {
		return fmt.Errorf("备份中没有 level.dat")
	}
	old := savesDir + ".old-" + time.Now().Format("20060102-150405")
	markerPath := filepath.Join(backupsDir, ".restore-"+time.Now().Format("20060102-150405")+".json")
	marker, _ := json.Marshal(restoreMarker{Saves: savesDir, Old: old})
	if err := os.WriteFile(markerPath, marker, 0o644); err != nil {
		return err
	}
	if err := os.Rename(savesDir, old); err != nil && !os.IsNotExist(err) {
		_ = os.Remove(markerPath)
		return err
	}
	if err := os.Rename(tmp, savesDir); err != nil {
		_ = os.Rename(old, savesDir)
		_ = os.Remove(markerPath)
		return err
	}
	_ = os.RemoveAll(old)
	_ = os.Remove(markerPath)
	return nil
}

func writeBackupMeta(path string, backup *Backup) error {
	data, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path+".json", data, 0o644)
}

func entryTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

func extractTarGz(path, root string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := safeJoin(root, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
}

func hasLevelDat(root string) bool {
	found := false
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Base(path) == "level.dat" {
			found = true
			return io.EOF
		}
		return nil
	})
	return found
}

func safeJoin(root, name string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(name))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe archive path %q", name)
	}
	return filepath.Join(root, clean), nil
}
