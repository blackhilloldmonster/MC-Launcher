package wails

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"mc-launcher/internal/offline"
	"mc-launcher/internal/proc"
)

const (
	scanTTL          = 30 * time.Minute
	importSafetyBase = 256 << 20
)

type scanEntry struct {
	scan    *offline.ScanResult
	created time.Time
}

// ImportRunning identifies a game process that blocks shared-resource writes.
type ImportRunning struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	VersionID string `json:"versionId"`
}

// LocalScanCounts is the compact scan summary sent to the UI.
type LocalScanCounts struct {
	Total       int `json:"total"`
	Copy        int `json:"copy"`
	SkipValid   int `json:"skipValid"`
	SkipInvalid int `json:"skipInvalid"`
	Missing     int `json:"missing"`
	Invalid     int `json:"invalid"`
}

// LocalScanSummary avoids sending thousands of per-file entries to the UI.
type LocalScanSummary struct {
	ScanID        string          `json:"scanId"`
	SourcePath    string          `json:"sourcePath"`
	TargetRoot    string          `json:"targetRoot"`
	Mode          string          `json:"mode"`
	Versions      []string        `json:"versions"`
	Counts        LocalScanCounts `json:"counts"`
	Bytes         int64           `json:"bytes"`
	RequiredBytes int64           `json:"requiredBytes"`
	Warnings      []string        `json:"warnings,omitempty"`
	Errors        []string        `json:"errors,omitempty"`
}

// ImportStatus is the pre-scan view of the shared target directory.
type ImportStatus struct {
	TargetRoot  string          `json:"targetRoot"`
	FreeBytes   int64           `json:"freeBytes"`
	Running     []ImportRunning `json:"running"`
	TargetError string          `json:"targetError,omitempty"`
}

// ScanInput is the local directory or ZIP selected for an offline import.
type ScanInput struct {
	SourcePath string   `json:"sourcePath"`
	TargetRoot string   `json:"targetRoot"`
	Mode       string   `json:"mode"`
	Versions   []string `json:"versions"`
}

// ImportPolicy controls whether invalid target files may be replaced.
type ImportPolicy struct {
	OverwriteInvalid bool `json:"overwriteInvalid"`
}

// ImportPreflight is recomputed after scanning and again before writing.
type ImportPreflight struct {
	ScanID        string          `json:"scanId"`
	TargetRoot    string          `json:"targetRoot"`
	ResourceBytes int64           `json:"resourceBytes"`
	SafetyBytes   int64           `json:"safetyBytes"`
	RequiredBytes int64           `json:"requiredBytes"`
	FreeBytes     int64           `json:"freeBytes"`
	Sufficient    bool            `json:"sufficient"`
	Writable      bool            `json:"writable"`
	Running       []ImportRunning `json:"running"`
	Blocking      string          `json:"blocking"`
	Detail        string          `json:"detail,omitempty"`
}

// ImportStatus reports the shared target and any running games.
func (s *LauncherService) ImportStatus() ImportStatus {
	target, err := s.importTarget("")
	if err != nil {
		return ImportStatus{TargetError: err.Error()}
	}
	status := ImportStatus{TargetRoot: target, Running: s.runningInstances()}
	if err := ensureImportTarget(target); err != nil {
		status.TargetError = err.Error()
		return status
	}
	free, err := freeBytes(target)
	if err != nil {
		status.TargetError = "无法读取磁盘可用空间：" + err.Error()
		return status
	}
	status.FreeBytes = free
	return status
}

// ChooseImportDirectory opens the native directory picker.
func (s *LauncherService) ChooseImportDirectory() (string, error) {
	app := application.Get()
	if app == nil || app.Dialog == nil {
		return "", fmt.Errorf("文件选择器不可用")
	}
	selected, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		CanChooseDirectories: true,
		CanChooseFiles:       false,
		CanCreateDirectories: false,
		ResolvesAliases:      true,
		Title:                "选择包含 versions 与 assets 的 .minecraft 目录",
		ButtonText:           "选择此目录",
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(selected), nil
}

// OpenStorageSettings opens the macOS storage settings for the disk-space
// block card. It is best-effort because the preference URL differs by release.
func (s *LauncherService) OpenStorageSettings() error {
	if err := exec.Command("open", "x-apple.systempreferences:com.apple.settings.Storage").Start(); err == nil {
		return nil
	}
	return exec.Command("open", "-b", "com.apple.systempreferences").Start()
}

// ChooseImportZip opens the native picker for a resource ZIP.
func (s *LauncherService) ChooseImportZip() (string, error) {
	app := application.Get()
	if app == nil || app.Dialog == nil {
		return "", fmt.Errorf("文件选择器不可用")
	}
	selected, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		CanChooseDirectories: false,
		CanChooseFiles:       true,
		ResolvesAliases:      true,
		Title:                "选择资源包 ZIP",
		ButtonText:           "选择此资源包",
		Filters:              []application.FileFilter{{DisplayName: "资源包 ZIP (*.zip)", Pattern: "*.zip"}},
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(selected), nil
}

// ScanLocalResources scans a local .minecraft directory or ZIP without writing the target.
func (s *LauncherService) ScanLocalResources(input ScanInput) (string, error) {
	source := strings.TrimSpace(input.SourcePath)
	if source == "" {
		return "", fmt.Errorf("请选择包含 versions 与 assets 的 .minecraft 目录")
	}
	target, err := s.importTarget(input.TargetRoot)
	if err != nil {
		return "", err
	}
	if err := ensureImportTarget(target); err != nil {
		return "", err
	}
	if running := s.runningInstances(); len(running) > 0 {
		return "", fmt.Errorf("有游戏正在运行，请先停止游戏后再扫描")
	}
	mode := offline.Mode(strings.TrimSpace(input.Mode))
	if mode == "" {
		mode = offline.ModeDirectory
	}
	if mode != offline.ModeDirectory && mode != offline.ModeZip {
		return "", fmt.Errorf("导入来源需为 directory 或 zip")
	}
	versions, err := cleanVersions(input.Versions)
	if err != nil {
		return "", err
	}
	staging := s.stagingRoot
	if staging == "" {
		staging = filepath.Join(s.appDir(), "cache", "import")
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", err
	}
	return s.tasks.StartWithResult("import-scan", "", func(ctx context.Context, report func(TaskProgress)) (any, error) {
		report(TaskProgress{Stage: "扫描资源", Message: source})
		scan, err := offline.Scan(ctx, offline.ScanOptions{
			SourcePath:  source,
			TargetRoot:  target,
			StagingRoot: staging,
			Mode:        mode,
			Versions:    versions,
			Progress: func(p offline.ScanProgress) {
				report(TaskProgress{Stage: p.Stage, Done: p.Done, Total: p.Total, Message: p.Current})
			},
		})
		if err != nil {
			return nil, err
		}
		s.registerScan(scan)
		return summarizeScan(scan), nil
	}), nil
}

// ImportPreflight recomputes running/disk/write checks for a scan result.
func (s *LauncherService) ImportPreflight(scanID string) (ImportPreflight, error) {
	scan, err := s.lookupScan(scanID)
	if err != nil {
		return ImportPreflight{}, err
	}
	return s.preflight(scan)
}

// StartLocalImport starts writing a previously scanned plan.
func (s *LauncherService) StartLocalImport(scanID string, policy ImportPolicy) (string, error) {
	scan, err := s.lookupScan(scanID)
	if err != nil {
		return "", err
	}
	pre, err := s.preflight(scan)
	if err != nil {
		return "", err
	}
	if pre.Blocking != "" {
		return "", fmt.Errorf("%s", pre.Detail)
	}

	s.importMu.Lock()
	if s.importActive {
		s.importMu.Unlock()
		return "", fmt.Errorf("已有导入任务正在进行，请等待完成或取消")
	}
	s.importActive = true
	s.importMu.Unlock()

	return s.tasks.StartWithResult("import", "", func(ctx context.Context, report func(TaskProgress)) (any, error) {
		defer func() {
			s.importMu.Lock()
			s.importActive = false
			s.importMu.Unlock()
		}()
		// Recheck immediately before writing in case a game started after the
		// policy page was rendered.
		if pre, err := s.preflight(scan); err != nil {
			return nil, err
		} else if pre.Blocking != "" {
			return nil, fmt.Errorf("%s", pre.Detail)
		}
		report(TaskProgress{Stage: "准备导入", Message: scan.SourcePath})
		result, err := offline.Import(ctx, scan, offline.ImportPolicy{OverwriteInvalid: policy.OverwriteInvalid}, func(p offline.ImportProgress) {
			report(TaskProgress{
				Stage: p.Stage, Done: p.Done, Total: p.Total,
				BytesDone: p.BytesDone, BytesTotal: p.BytesTotal, Message: p.Current,
			})
		})
		if err != nil {
			return result, err
		}
		report(TaskProgress{Stage: "完成", Done: result.Copied + result.Replaced, Total: result.Copied + result.Replaced, Message: "导入完成"})
		return result, nil
	}), nil
}

// HasLocalVersion reports whether the instance version JSON already exists in
// the shared directory, so automatic entry checks can stay offline.
func (s *LauncherService) HasLocalVersion(instanceID string) bool {
	if s.instances == nil {
		return false
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return false
	}
	target, err := s.importTarget("")
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(target, "versions", inst.VersionID, inst.VersionID+".json"))
	return err == nil
}

// VerifyLocal checks an instance version against the local shared directory
// without fetching metadata from the network.
func (s *LauncherService) VerifyLocal(instanceID string) (string, error) {
	if s.instances == nil {
		return "", fmt.Errorf("instance store is not ready")
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return "", err
	}
	target, err := s.importTarget("")
	if err != nil {
		return "", err
	}
	if err := ensureImportTarget(target); err != nil {
		return "", err
	}
	staging := s.stagingRoot
	if staging == "" {
		staging = filepath.Join(s.appDir(), "cache", "import")
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", err
	}
	return s.tasks.StartWithResult("verify-local", instanceID, func(ctx context.Context, report func(TaskProgress)) (any, error) {
		report(TaskProgress{Stage: "本地校验", Message: inst.VersionID})
		result, err := offline.Scan(ctx, offline.ScanOptions{
			SourcePath:  target,
			TargetRoot:  target,
			StagingRoot: staging,
			Mode:        offline.ModeDirectory,
			Versions:    []string{inst.VersionID},
			Progress: func(p offline.ScanProgress) {
				report(TaskProgress{Stage: p.Stage, Done: p.Done, Total: p.Total, Message: p.Current})
			},
		})
		if err != nil {
			return nil, err
		}
		return summarizeScan(result), nil
	}), nil
}

// StopAllInstances requests a graceful stop for every running game.
func (s *LauncherService) StopAllInstances() error {
	s.processMu.Lock()
	procs := make(map[string]*proc.Process, len(s.processes))
	for id, p := range s.processes {
		procs[id] = p
	}
	s.processMu.Unlock()
	var errs []error
	for id, p := range procs {
		if p == nil || !p.Running() {
			continue
		}
		if err := p.Stop(5 * time.Second); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (s *LauncherService) preflight(scan *offline.ScanResult) (ImportPreflight, error) {
	if scan == nil {
		return ImportPreflight{}, fmt.Errorf("扫描结果为空")
	}
	target := scan.TargetRoot
	pre := ImportPreflight{
		ScanID: scan.ScanID, TargetRoot: target, ResourceBytes: scan.RequiredBytes,
		Running: s.runningInstances(),
	}
	pre.SafetyBytes = pre.ResourceBytes/10 + importSafetyBase
	pre.RequiredBytes = pre.ResourceBytes + pre.SafetyBytes

	free, freeErr := freeBytes(target)
	if freeErr == nil {
		pre.FreeBytes = free
		pre.Sufficient = free >= pre.RequiredBytes
	} else {
		pre.Detail = "无法读取磁盘可用空间：" + freeErr.Error()
	}
	if err := checkWritable(target); err != nil {
		pre.Writable = false
		if pre.Detail == "" {
			pre.Detail = "目标目录不可写：" + err.Error()
		}
	} else {
		pre.Writable = true
	}

	switch {
	case len(pre.Running) > 0:
		pre.Blocking = "running"
		pre.Detail = "有游戏正在运行，导入会修改共享资源目录。请先停止游戏并重新检测。"
	case !pre.Writable:
		pre.Blocking = "target"
	case !pre.Sufficient:
		pre.Blocking = "disk"
		if pre.Detail == "" {
			pre.Detail = fmt.Sprintf("磁盘空间不足：至少需要 %s，当前可用 %s", formatBytes(pre.RequiredBytes), formatBytes(pre.FreeBytes))
		}
	}
	return pre, nil
}

func summarizeScan(scan *offline.ScanResult) LocalScanSummary {
	if scan == nil {
		return LocalScanSummary{}
	}
	return LocalScanSummary{
		ScanID: scan.ScanID, SourcePath: scan.SourcePath, TargetRoot: scan.TargetRoot,
		Mode: string(scan.Mode), Versions: append([]string(nil), scan.Versions...),
		Counts: LocalScanCounts{
			Total: scan.Counts.Total, Copy: scan.Counts.Copy, SkipValid: scan.Counts.SkipValid,
			SkipInvalid: scan.Counts.SkipInvalid, Missing: scan.Counts.Missing, Invalid: scan.Counts.Invalid,
		},
		Bytes: scan.Bytes, RequiredBytes: scan.RequiredBytes,
		Warnings: append([]string(nil), scan.Warnings...), Errors: append([]string(nil), scan.Errors...),
	}
}

func (s *LauncherService) importTarget(raw string) (string, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		target = s.targetRoot
	}
	if target == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		target = filepath.Join(home, ".minecraft")
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func (s *LauncherService) registerScan(scan *offline.ScanResult) {
	if scan == nil {
		return
	}
	now := time.Now()
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	for id, entry := range s.scans {
		if now.Sub(entry.created) > scanTTL {
			delete(s.scans, id)
		}
	}
	s.scans[scan.ScanID] = scanEntry{scan: scan, created: now}
}

func (s *LauncherService) lookupScan(scanID string) (*offline.ScanResult, error) {
	scanID = strings.TrimSpace(scanID)
	if scanID == "" {
		return nil, fmt.Errorf("缺少扫描编号，请重新扫描")
	}
	now := time.Now()
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	entry, ok := s.scans[scanID]
	if !ok {
		return nil, fmt.Errorf("扫描结果已过期，请重新扫描")
	}
	if now.Sub(entry.created) > scanTTL {
		delete(s.scans, scanID)
		return nil, fmt.Errorf("扫描结果已过期，请重新扫描")
	}
	return entry.scan, nil
}

func (s *LauncherService) runningInstances() []ImportRunning {
	s.processMu.Lock()
	ids := make([]string, 0, len(s.processes))
	for id, p := range s.processes {
		if p != nil && p.Running() {
			ids = append(ids, id)
		}
	}
	s.processMu.Unlock()
	out := make([]ImportRunning, 0, len(ids))
	for _, id := range ids {
		item := ImportRunning{ID: id, Name: id}
		if s.instances != nil {
			if inst, err := s.instances.Load(id); err == nil {
				item.Name = inst.Name
				item.VersionID = inst.VersionID
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func ensureImportTarget(target string) error {
	info, err := os.Lstat(target)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("目标目录不能是符号链接")
		}
		if !info.IsDir() {
			return fmt.Errorf("目标路径不是目录")
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	return os.MkdirAll(target, 0o755)
}

func checkWritable(target string) error {
	f, err := os.CreateTemp(target, ".mcl-write-test-")
	if err != nil {
		return err
	}
	name := f.Name()
	_, writeErr := f.WriteString("ok")
	closeErr := f.Close()
	removeErr := os.Remove(name)
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return removeErr
}

func freeBytes(target string) (int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(target, &stat); err != nil {
		return 0, err
	}
	return int64(stat.Bavail) * int64(stat.Bsize), nil
}

func cleanVersions(raw []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		if item == "." || item == ".." || strings.ContainsAny(item, `/\`) || filepath.Base(item) != item {
			return nil, fmt.Errorf("版本名称不合法：%q", item)
		}
		seen[item] = true
		out = append(out, item)
	}
	return out, nil
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
