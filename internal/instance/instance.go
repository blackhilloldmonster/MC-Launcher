// Package instance manages per-instance directories and instance.json.
package instance

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"mc-launcher/internal/appdir"
	"mc-launcher/internal/store"
)

// Instance is the persisted instance configuration (requirements §9.2).
type Instance struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	VersionID     string    `json:"versionId"`
	JavaPath      string    `json:"javaPath"`
	PlayerName    string    `json:"playerName,omitempty"`
	MaxMemoryMB   int       `json:"maxMemoryMB"`
	ExtraJVMArgs  []string  `json:"extraJvmArgs"`
	ExtraGameArgs []string  `json:"extraGameArgs"`
	Fullscreen    bool      `json:"fullscreen"`
	Resolution    string    `json:"resolution"`
	HideLauncher  bool      `json:"hideLauncher"`
	AutoBackup    bool      `json:"autoBackup"`
	BackupKeep    int       `json:"backupKeep"`
	CreatedAt     time.Time `json:"createdAt"`
}

// Store manages instances under Root.
type Store struct {
	Root     string
	TrashDir string
}

var resolutionPattern = regexp.MustCompile(`^[0-9]{3,5}x[0-9]{3,5}$`)

// NewStore creates an instance store. Empty paths use macOS defaults.
func NewStore(root, trashDir string) (*Store, error) {
	if root == "" {
		support, err := appdir.SupportDir()
		if err != nil {
			return nil, err
		}
		root = filepath.Join(support, "instances")
	}
	if trashDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		trashDir = filepath.Join(home, ".Trash")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Store{Root: root, TrashDir: trashDir}, nil
}

// List returns valid instances, sorted by creation time.
func (s *Store) List() ([]Instance, error) {
	entries, err := os.ReadDir(s.Root)
	if err != nil {
		return nil, err
	}
	var out []Instance
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		inst, err := s.Load(entry.Name())
		if err != nil {
			continue
		}
		out = append(out, *inst)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].Name < out[j].Name
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

// Load reads one instance by id.
func (s *Store) Load(id string) (*Instance, error) {
	if err := validateID(id); err != nil {
		return nil, err
	}
	var inst Instance
	if err := store.ReadJSON(s.ConfigPath(id), &inst); err != nil {
		return nil, err
	}
	if inst.ID == "" {
		inst.ID = id
	}
	return &inst, nil
}

// Create validates and persists a new instance, creating its directories.
func (s *Store) Create(inst Instance) (*Instance, error) {
	if inst.ID == "" {
		inst.ID = fmt.Sprintf("inst-%d", time.Now().UnixNano())
	}
	if err := validateID(inst.ID); err != nil {
		return nil, err
	}
	normalize(&inst)
	if err := Validate(&inst); err != nil {
		return nil, err
	}
	if _, err := os.Stat(s.ConfigPath(inst.ID)); err == nil {
		return nil, fmt.Errorf("instance %q already exists", inst.ID)
	}
	if err := os.MkdirAll(s.GameDir(inst.ID), 0o755); err != nil {
		return nil, err
	}
	for _, dir := range []string{filepath.Join(s.GameDir(inst.ID), "saves"), s.BackupsDir(inst.ID), s.LogsDir(inst.ID)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	if err := store.WriteJSON(s.ConfigPath(inst.ID), &inst); err != nil {
		return nil, err
	}
	return &inst, nil
}

// Update preserves ID/CreatedAt and rewrites instance.json.
func (s *Store) Update(inst Instance) (*Instance, error) {
	current, err := s.Load(inst.ID)
	if err != nil {
		return nil, err
	}
	inst.CreatedAt = current.CreatedAt
	normalize(&inst)
	if err := Validate(&inst); err != nil {
		return nil, err
	}
	if err := store.WriteJSON(s.ConfigPath(inst.ID), &inst); err != nil {
		return nil, err
	}
	return &inst, nil
}

// Delete archives game/saves into backups and moves the instance to Trash.
func (s *Store) Delete(id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	instRoot := s.InstanceRoot(id)
	if _, err := os.Stat(instRoot); err != nil {
		return err
	}
	saves := filepath.Join(s.GameDir(id), "saves")
	if info, err := os.Stat(saves); err == nil && info.IsDir() {
		if err := os.MkdirAll(s.BackupsDir(id), 0o755); err != nil {
			return err
		}
		name := time.Now().Format("20060102-150405") + "_deleted_instance.tar.gz"
		if err := archiveDir(saves, filepath.Join(s.BackupsDir(id), name)); err != nil {
			return fmt.Errorf("archive saves: %w", err)
		}
	}
	if err := os.MkdirAll(s.TrashDir, 0o755); err != nil {
		return err
	}
	target := filepath.Join(s.TrashDir, id+"-"+time.Now().Format("20060102-150405"))
	return os.Rename(instRoot, target)
}

// DeletePermanently removes the complete instance directory, including game
// data, saves, backups, logs, natives, and instance.json. Shared ~/.minecraft
// resources and application-level runtimes are not touched. This operation is
// irreversible.
func (s *Store) DeletePermanently(id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	instRoot := s.InstanceRoot(id)
	if filepath.Clean(instRoot) == filepath.Clean(s.Root) {
		return fmt.Errorf("refusing to delete instance root")
	}
	if _, err := os.Lstat(instRoot); err != nil {
		return err
	}
	if err := os.RemoveAll(instRoot); err != nil {
		return fmt.Errorf("remove instance %q: %w", id, err)
	}
	return nil
}

func (s *Store) InstanceRoot(id string) string { return filepath.Join(s.Root, id) }
func (s *Store) GameDir(id string) string      { return filepath.Join(s.InstanceRoot(id), "game") }
func (s *Store) BackupsDir(id string) string   { return filepath.Join(s.InstanceRoot(id), "backups") }
func (s *Store) LogsDir(id string) string      { return filepath.Join(s.InstanceRoot(id), "logs") }
func (s *Store) ConfigPath(id string) string {
	return filepath.Join(s.InstanceRoot(id), "instance.json")
}

// Validate enforces FR-15 constraints.
func Validate(inst *Instance) error {
	if inst == nil {
		return fmt.Errorf("nil instance")
	}
	name := strings.TrimSpace(inst.Name)
	if name == "" || len([]rune(name)) > 32 {
		return fmt.Errorf("实例名称需为 1–32 个字符")
	}
	if strings.TrimSpace(inst.VersionID) == "" {
		return fmt.Errorf("必须选择目标版本")
	}
	if inst.MaxMemoryMB < 512 || inst.MaxMemoryMB > 3072 {
		return fmt.Errorf("最大内存需在 512–3072 MB 之间")
	}
	if inst.BackupKeep < 1 || inst.BackupKeep > 20 {
		return fmt.Errorf("备份保留份数需在 1–20 之间")
	}
	if inst.Resolution != "" && !resolutionPattern.MatchString(inst.Resolution) {
		return fmt.Errorf("分辨率格式应为 宽x高，例如 1280x720")
	}
	return nil
}

func normalize(inst *Instance) {
	inst.Name = strings.TrimSpace(inst.Name)
	inst.VersionID = strings.TrimSpace(inst.VersionID)
	inst.PlayerName = strings.TrimSpace(inst.PlayerName)
	if inst.MaxMemoryMB == 0 {
		inst.MaxMemoryMB = 2048
	}
	if inst.BackupKeep == 0 {
		inst.BackupKeep = 5
	}
	if inst.CreatedAt.IsZero() {
		inst.CreatedAt = time.Now()
	}
}

func validateID(id string) error {
	if id == "" || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return fmt.Errorf("invalid instance id %q", id)
	}
	return nil
}

func archiveDir(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	walkErr := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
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
		if info.Mode().IsRegular() {
			srcFile, err := os.Open(path)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(tw, srcFile)
			closeErr := srcFile.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		}
		return nil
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
