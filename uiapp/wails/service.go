package wails

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mc-launcher/internal/appdir"
	"mc-launcher/internal/download"
	"mc-launcher/internal/identity"
	"mc-launcher/internal/instance"
	"mc-launcher/internal/launch"
	"mc-launcher/internal/meta"
	"mc-launcher/internal/proc"
	"mc-launcher/internal/runtime"
	"mc-launcher/internal/save"
	"mc-launcher/internal/source"
	"mc-launcher/internal/store"
	"mc-launcher/internal/version"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// LauncherService exposes instance and prepare operations to the Vue layer.
type LauncherService struct {
	instances    *instance.Store
	tasks        *TaskManager
	settingsPath string
	processMu    sync.Mutex
	processes    map[string]*proc.Process
	lastExit     map[string]proc.Exit

	scanMu       sync.Mutex
	scans        map[string]scanEntry
	importMu     sync.Mutex
	importActive bool
	stagingRoot  string
	targetRoot   string
}

// NewLauncherService creates the service registered with Wails.
func NewLauncherService(instances *instance.Store) *LauncherService {
	support := supportDir()
	home, _ := os.UserHomeDir()
	return &LauncherService{
		instances:    instances,
		tasks:        NewTaskManager(),
		settingsPath: filepath.Join(support, "settings.json"),
		processes:    map[string]*proc.Process{},
		lastExit:     map[string]proc.Exit{},
		scans:        map[string]scanEntry{},
		stagingRoot:  filepath.Join(support, "cache", "import"),
		targetRoot:   filepath.Join(home, ".minecraft"),
	}
}

// Ping is a minimal binding smoke-test method.
func (s *LauncherService) Ping() string { return "pong" }

// Version returns the application version shown in Settings/About.
func (s *LauncherService) Version() string { return version.Version }

// PreviewUUID derives the offline UUID for a player name without saving.
func (s *LauncherService) PreviewUUID(name string) (string, error) {
	return identity.UUID(strings.TrimSpace(name))
}

// ListInstances returns persisted instances; empty when the store is nil.
func (s *LauncherService) ListInstances() []Instance {
	if s.instances == nil {
		return []Instance{}
	}
	list, err := s.instances.List()
	if err != nil {
		return []Instance{}
	}
	out := make([]Instance, 0, len(list))
	for _, inst := range list {
		out = append(out, toDTO(inst))
	}
	return out
}

// CreateInstance validates and creates an instance.
func (s *LauncherService) CreateInstance(input InstanceInput) (Instance, error) {
	if s.instances == nil {
		return Instance{}, fmt.Errorf("instance store is not ready")
	}
	inst, err := s.instances.Create(instance.Instance{
		Name:        input.Name,
		PlayerName:  input.PlayerName,
		VersionID:   input.VersionID,
		JavaPath:    input.JavaPath,
		MaxMemoryMB: input.MaxMemoryMB,
		AutoBackup:  input.AutoBackup,
		BackupKeep:  input.BackupKeep,
	})
	if err != nil {
		return Instance{}, err
	}
	return toDTO(*inst), nil
}

// UpdateInstance updates an existing instance.
func (s *LauncherService) UpdateInstance(input Instance) (Instance, error) {
	if s.instances == nil {
		return Instance{}, fmt.Errorf("instance store is not ready")
	}
	inst, err := s.instances.Update(instance.Instance{
		ID:          input.ID,
		Name:        input.Name,
		PlayerName:  input.PlayerName,
		VersionID:   input.VersionID,
		JavaPath:    input.JavaPath,
		MaxMemoryMB: input.MaxMemoryMB,
		AutoBackup:  input.AutoBackup,
		BackupKeep:  input.BackupKeep,
	})
	if err != nil {
		return Instance{}, err
	}
	return toDTO(*inst), nil
}

// DeleteInstance removes an instance. When deleteData is false it archives
// game/saves and moves the instance to Trash; when true it permanently removes
// the entire instance directory.
func (s *LauncherService) DeleteInstance(id string, deleteData bool) error {
	if s.instances == nil {
		return fmt.Errorf("instance store is not ready")
	}
	if err := s.requireNotRunning(id); err != nil {
		return err
	}
	if s.tasks != nil && s.tasks.HasActive(id) {
		return fmt.Errorf("该实例有任务进行中，请先取消或等待完成")
	}
	if _, err := s.instances.Load(id); err != nil {
		return err
	}
	if deleteData {
		return s.instances.DeletePermanently(id)
	}
	return s.instances.Delete(id)
}

// RevealInstance opens the instance directory in Finder.
func (s *LauncherService) RevealInstance(id string) error {
	if s.instances == nil {
		return fmt.Errorf("instance store is not ready")
	}
	if _, err := s.instances.Load(id); err != nil {
		return err
	}
	return exec.Command("open", s.instances.InstanceRoot(id)).Start()
}

// GetSettings loads settings.json, falling back to defaults.
func (s *LauncherService) GetSettings() Settings {
	out := Settings{PlayerName: "Steve", Concurrency: 8, LogKeep: 10, Theme: "system", TrayIconStyle: "color", DownloadSource: "auto", FirstRun: true}
	if s.settingsPath != "" {
		if err := store.ReadJSON(s.settingsPath, &out); err == nil {
			out.FirstRun = false
		}
	}
	if out.PlayerName == "" {
		out.PlayerName = "Steve"
	}
	if out.Concurrency <= 0 {
		out.Concurrency = 8
	}
	if out.LogKeep <= 0 {
		out.LogKeep = 10
	}
	if out.Theme == "" {
		out.Theme = "system"
	}
	if out.TrayIconStyle != "mono" {
		out.TrayIconStyle = "color"
	}
	if out.DownloadSource != "official" && out.DownloadSource != "china" {
		out.DownloadSource = "auto"
	}
	if uuid, err := identity.UUID(out.PlayerName); err == nil {
		out.PlayerUUID = uuid
	}
	return out
}

func (s *LauncherService) seedMetadata() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	_ = meta.WriteSeedMetadata(s.appDir(), filepath.Join(home, ".minecraft"))
}

// RefreshMetadata overwrites the local metadata cache with the embedded seed.
func (s *LauncherService) RefreshMetadata() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if err := meta.RefreshSeedMetadata(s.appDir(), filepath.Join(home, ".minecraft")); err != nil {
		return "", err
	}
	return "内置元数据已刷新", nil
}

func (s *LauncherService) downloadSnapshot() (source.Snapshot, error) {
	return source.NewSnapshot(source.ID(s.GetSettings().DownloadSource))
}

func (s *LauncherService) fetchManifest(ctx context.Context, snap source.Snapshot) (*meta.Manifest, error) {
	cache := filepath.Join(s.appDir(), "cache", "version_manifest_v2.json")
	var attempts []error
	for _, candidate := range snap.Candidates(source.KindManifest, source.OfficialManifestURL, "") {
		manifest, err := meta.FetchManifestFrom(ctx, http.DefaultClient, candidate.URL, cache, false)
		if err == nil {
			return manifest, nil
		}
		attempts = append(attempts, fmt.Errorf("%s: %w", candidate.Source.ID, err))
	}
	if len(attempts) == 0 {
		attempts = append(attempts, fmt.Errorf("no manifest candidate"))
	}
	if seeded, seedErr := meta.SeedManifest(); seedErr == nil {
		return seeded, nil
	}
	return nil, fmt.Errorf("fetch manifest (%s): %w", snap.ID, errors.Join(attempts...))
}

func (s *LauncherService) fetchVersion(ctx context.Context, snap source.Snapshot, manifest *meta.Manifest, versionID, minecraftDir string) (*meta.VersionDetail, error) {
	summary, ok := meta.FindSummary(manifest, versionID)
	if !ok {
		return nil, fmt.Errorf("版本 %s 不在清单中", versionID)
	}
	var attempts []error
	for _, candidate := range snap.Candidates(source.KindVersion, summary.URL, versionID) {
		version, err := meta.FetchVersion(ctx, http.DefaultClient, candidate.URL, meta.VersionCachePath(minecraftDir, versionID))
		if err == nil {
			return version, nil
		}
		attempts = append(attempts, fmt.Errorf("%s: %w", candidate.Source.ID, err))
	}
	if len(attempts) == 0 {
		attempts = append(attempts, fmt.Errorf("no version candidate"))
	}
	if seeded, seedErr := meta.SeedVersion(versionID); seedErr == nil {
		return seeded, nil
	}
	return nil, fmt.Errorf("fetch version %s (%s): %w", versionID, snap.ID, errors.Join(attempts...))
}

func (s *LauncherService) resolveVersion(ctx context.Context, snap source.Snapshot, manifest *meta.Manifest, versionID, minecraftDir string) (*meta.VersionDetail, error) {
	return meta.Resolve(versionID, func(id string) (*meta.VersionDetail, error) {
		return s.fetchVersion(ctx, snap, manifest, id, minecraftDir)
	})
}

// SaveSettings validates and persists settings.json atomically.
func (s *LauncherService) SaveSettings(input Settings) (Settings, error) {
	input.PlayerName = strings.TrimSpace(input.PlayerName)
	if err := identity.ValidateName(input.PlayerName); err != nil {
		return Settings{}, err
	}
	if input.Concurrency < 1 || input.Concurrency > 32 {
		return Settings{}, fmt.Errorf("并发数需在 1–32 之间")
	}
	if input.LogKeep < 1 || input.LogKeep > 50 {
		return Settings{}, fmt.Errorf("日志保留份数需在 1–50 之间")
	}
	switch input.Theme {
	case "dark", "light", "system":
	default:
		return Settings{}, fmt.Errorf("主题需为 dark/light/system")
	}
	if input.TrayIconStyle == "" {
		input.TrayIconStyle = "color"
	}
	switch input.TrayIconStyle {
	case "color", "mono":
	default:
		return Settings{}, fmt.Errorf("托盘图标需为 color/mono")
	}
	if input.DownloadSource == "" {
		input.DownloadSource = "auto"
	}
	switch input.DownloadSource {
	case "auto", "official", "china":
	default:
		return Settings{}, fmt.Errorf("下载源需为 auto/official/china")
	}
	if s.settingsPath == "" {
		return Settings{}, fmt.Errorf("settings path is not configured")
	}
	if uuid, err := identity.UUID(input.PlayerName); err == nil {
		input.PlayerUUID = uuid
	} else {
		return Settings{}, err
	}
	input.FirstRun = false
	if err := store.WriteJSON(s.settingsPath, &input); err != nil {
		return Settings{}, err
	}
	if app := application.Get(); app != nil {
		app.Event.Emit("settings:tray", input.TrayIconStyle)
	}
	return input, nil
}

// Prepare starts a task that fetches metadata, resolves Java, and downloads
// the client/libraries/assets for an instance.
func (s *LauncherService) Prepare(instanceID string) (string, error) {
	if s.instances == nil {
		return "", fmt.Errorf("instance store is not ready")
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return "", err
	}
	s.seedMetadata()
	return s.tasks.Start("prepare", instanceID, func(ctx context.Context, report func(TaskProgress)) error {
		snap, err := s.downloadSnapshot()
		if err != nil {
			return err
		}
		return s.prepare(ctx, instanceID, snap, report)
	}), nil
}

// PrefetchRuntime is kept for binding compatibility. OSS configuration was
// removed; runtime installation is explicit via RuntimeSources.
func (s *LauncherService) PrefetchRuntime(instanceID string) (string, error) {
	if s.instances == nil {
		return "", fmt.Errorf("instance store is not ready")
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return "", err
	}
	return "", nil
}

// LaunchInstance prepares resources, builds the Java argv, and starts the game.
func (s *LauncherService) LaunchInstance(instanceID string) (string, error) {
	if s.instances == nil {
		return "", fmt.Errorf("instance store is not ready")
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return "", err
	}
	s.seedMetadata()
	s.processMu.Lock()
	if p := s.processes[instanceID]; p != nil && p.Running() {
		s.processMu.Unlock()
		return "", fmt.Errorf("实例正在运行")
	}
	s.processMu.Unlock()
	return s.tasks.Start("launch", instanceID, func(ctx context.Context, report func(TaskProgress)) error {
		_, err := s.launchInstance(ctx, instanceID, report)
		return err
	}), nil
}

// StopInstance stops the game process group for an instance.
func (s *LauncherService) StopInstance(instanceID string) error {
	s.processMu.Lock()
	p := s.processes[instanceID]
	s.processMu.Unlock()
	if p == nil {
		return nil
	}
	return p.Stop(5 * time.Second)
}

// InstanceProcess returns the current process state for an instance.
func (s *LauncherService) InstanceProcess(instanceID string) ProcessState {
	s.processMu.Lock()
	defer s.processMu.Unlock()
	if p := s.processes[instanceID]; p != nil {
		exit, finished := p.Exit()
		state := ProcessState{
			Running:  p.Running(),
			PID:      p.PID,
			LogPath:  p.LogPath,
			Finished: finished,
			ExitCode: exit.Code,
		}
		if finished {
			state.Message = proc.Diagnose(p.LogPath, exit.Code)
			state.CrashReport = proc.LatestCrashReport(s.instances.GameDir(instanceID))
		} else {
			state.Message = "运行中"
		}
		return state
	}
	if exit, ok := s.lastExit[instanceID]; ok {
		logPath := filepath.Join(s.instances.LogsDir(instanceID), "latest.log")
		return ProcessState{Finished: true, ExitCode: exit.Code, LogPath: logPath, Message: proc.Diagnose(logPath, exit.Code), CrashReport: proc.LatestCrashReport(s.instances.GameDir(instanceID))}
	}
	return ProcessState{Message: "未启动"}
}

// LogTail returns the last lines of the instance latest.log.
func (s *LauncherService) LogTail(instanceID string, lines int) []string {
	if s.instances == nil {
		return []string{}
	}
	path := filepath.Join(s.instances.LogsDir(instanceID), "latest.log")
	out, err := proc.Tail(path, lines)
	if err != nil {
		return []string{}
	}
	return out
}

func (s *LauncherService) launchInstance(ctx context.Context, instanceID string, report func(TaskProgress)) (*proc.Process, error) {
	snap, err := s.downloadSnapshot()
	if err != nil {
		return nil, err
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return nil, err
	}
	_ = save.RecoverRestore(filepath.Join(s.instances.GameDir(instanceID), "saves"), s.instances.BackupsDir(instanceID))
	s.autoBackup(instanceID, inst, report)
	if err := s.prepare(ctx, instanceID, snap, report); err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	minecraftDir := filepath.Join(home, ".minecraft")
	version, err := s.resolveVersionForInstance(ctx, snap, inst.VersionID, minecraftDir)
	if err != nil {
		return nil, err
	}
	env := meta.CurrentEnvironment()
	libraries, err := meta.EnabledLibraries(version, env)
	if err != nil {
		return nil, err
	}
	settings := s.GetSettings()
	major, component := 8, "jre-legacy"
	if version.JavaVersion != nil {
		major = version.JavaVersion.MajorVersion
		component = version.JavaVersion.Component
	}
	report(TaskProgress{Stage: "解析 Java", Message: component})
	dl := download.New(http.DefaultClient)
	dl.Concurrency = settings.Concurrency
	resolved, err := runtime.Resolve(ctx, runtime.ResolveOptions{
		Component:    component,
		Major:        major,
		Platform:     runtime.HostPlatform(),
		RuntimesRoot: filepath.Join(s.appDir(), "runtimes"),
		Client:       http.DefaultClient,
		Downloader:   dl,
		Snapshot:     snap,
	})
	if err != nil {
		return nil, err
	}
	nativesDir := filepath.Join(s.instances.GameDir(instanceID), "natives")
	report(TaskProgress{Stage: "解压 natives", Message: nativesDir})
	if err := launch.ExtractNatives(libraries, filepath.Join(minecraftDir, "libraries"), nativesDir); err != nil {
		return nil, err
	}
	playerName := inst.PlayerName
	if playerName == "" {
		playerName = settings.PlayerName
	}
	playerUUID, err := identity.UUIDNoDashes(playerName)
	if err != nil {
		return nil, err
	}
	width, height := parseResolution(inst.Resolution)
	logConfig := ""
	if version.Logging != nil && version.Logging.Client != nil && version.Logging.Client.File.URL != "" {
		logConfig = filepath.Join(minecraftDir, "assets", "log_configs", path.Base(version.Logging.Client.File.URL))
	}
	argv, err := launch.Build(launch.Options{
		Version:          version,
		Libraries:        libraries,
		Environment:      env,
		JavaPath:         resolved.Path,
		GameDir:          s.instances.GameDir(instanceID),
		AssetsDir:        filepath.Join(minecraftDir, "assets"),
		LibrariesDir:     filepath.Join(minecraftDir, "libraries"),
		ClientJar:        filepath.Join(minecraftDir, "versions", inst.VersionID, inst.VersionID+".jar"),
		NativesDir:       nativesDir,
		PlayerName:       playerName,
		UUID:             playerUUID,
		ResolutionWidth:  width,
		ResolutionHeight: height,
		Fullscreen:       inst.Fullscreen,
		ExtraJVMArgs:     inst.ExtraJVMArgs,
		ExtraGameArgs:    inst.ExtraGameArgs,
		LogConfigPath:    logConfig,
	})
	if err != nil {
		return nil, err
	}
	_ = os.WriteFile(filepath.Join(s.instances.LogsDir(instanceID), "launch-command.txt"), []byte(strings.Join(argv, "\n")+"\n"), 0o644)
	p, err := proc.Start(argv[0], argv[1:], s.instances.GameDir(instanceID), s.instances.LogsDir(instanceID), settings.LogKeep)
	if err != nil {
		return nil, err
	}
	s.processMu.Lock()
	s.processes[instanceID] = p
	delete(s.lastExit, instanceID)
	s.processMu.Unlock()
	go s.monitorProcess(instanceID, p)
	report(TaskProgress{Stage: "已启动", Done: 1, Total: 1, Message: fmt.Sprintf("PID %d", p.PID)})
	return p, nil
}

func (s *LauncherService) monitorProcess(instanceID string, p *proc.Process) {
	exit := <-p.Done()
	s.processMu.Lock()
	if s.processes[instanceID] == p {
		delete(s.processes, instanceID)
	}
	s.lastExit[instanceID] = exit
	s.processMu.Unlock()
}

func parseResolution(value string) (int, int) {
	if value == "" {
		return 0, 0
	}
	var width, height int
	if _, err := fmt.Sscanf(value, "%dx%d", &width, &height); err != nil {
		return 0, 0
	}
	return width, height
}

// ListWorlds scans an instance's saves directory.
func (s *LauncherService) ListWorlds(instanceID string) ([]WorldInfo, error) {
	if s.instances == nil {
		return nil, fmt.Errorf("instance store is not ready")
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return nil, err
	}
	savesDir := filepath.Join(s.instances.GameDir(instanceID), "saves")
	_ = save.RecoverRestore(savesDir, s.instances.BackupsDir(instanceID))
	worlds, err := save.ScanWorlds(savesDir)
	if err != nil {
		return nil, err
	}
	out := make([]WorldInfo, 0, len(worlds))
	for _, world := range worlds {
		out = append(out, WorldInfo{
			DirName: world.DirName, Name: world.Name, Mode: world.Mode, Version: world.Version,
			LastPlayed: world.LastPlayed.Format(time.RFC3339), SizeBytes: world.SizeBytes,
			IconPath: world.IconPath, Error: world.Error,
		})
	}
	return out, nil
}

// RenameWorld updates LevelName inside level.dat.
func (s *LauncherService) RenameWorld(instanceID, dirName, name string) error {
	if err := s.requireNotRunning(instanceID); err != nil {
		return err
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return err
	}
	return save.RenameWorld(filepath.Join(s.instances.GameDir(instanceID), "saves"), dirName, name)
}

// DeleteWorld moves a world to Trash.
func (s *LauncherService) DeleteWorld(instanceID, dirName string) error {
	if err := s.requireNotRunning(instanceID); err != nil {
		return err
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	_, err = save.DeleteWorld(filepath.Join(s.instances.GameDir(instanceID), "saves"), dirName, filepath.Join(home, ".Trash"))
	return err
}

// OpenWorld opens a world directory in Finder.
func (s *LauncherService) OpenWorld(instanceID, dirName string) error {
	if _, err := s.instances.Load(instanceID); err != nil {
		return err
	}
	return exec.Command("open", filepath.Join(s.instances.GameDir(instanceID), "saves", dirName)).Start()
}

// CreateBackup creates a manual backup with an optional note.
func (s *LauncherService) CreateBackup(instanceID, note string) (BackupInfo, error) {
	if err := s.requireNotRunning(instanceID); err != nil {
		return BackupInfo{}, err
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return BackupInfo{}, err
	}
	backup, err := save.CreateBackup(filepath.Join(s.instances.GameDir(instanceID), "saves"), s.instances.BackupsDir(instanceID), "manual", note)
	if err != nil {
		return BackupInfo{}, err
	}
	return toBackupInfo(*backup), nil
}

// ListBackups lists auto/manual/before_restore backups.
func (s *LauncherService) ListBackups(instanceID string) ([]BackupInfo, error) {
	if _, err := s.instances.Load(instanceID); err != nil {
		return nil, err
	}
	backups, err := save.ListBackups(s.instances.BackupsDir(instanceID))
	if err != nil {
		return nil, err
	}
	out := make([]BackupInfo, 0, len(backups))
	for _, backup := range backups {
		out = append(out, toBackupInfo(backup))
	}
	return out, nil
}

// RestoreBackup restores a backup after creating before_restore.
func (s *LauncherService) RestoreBackup(instanceID, backupPath string) error {
	if err := s.requireNotRunning(instanceID); err != nil {
		return err
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return err
	}
	backupsDir := s.instances.BackupsDir(instanceID)
	clean := filepath.Clean(backupPath)
	if !strings.HasPrefix(clean, filepath.Clean(backupsDir)+string(filepath.Separator)) {
		return fmt.Errorf("备份路径不在实例备份目录内")
	}
	return save.Restore(clean, filepath.Join(s.instances.GameDir(instanceID), "saves"), backupsDir)
}

// ExportWorld exports one world zip to ~/Downloads.
func (s *LauncherService) ExportWorld(instanceID, dirName string) (string, error) {
	if _, err := s.instances.Load(instanceID); err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(dirName)
	if name == "" {
		return "", fmt.Errorf("世界目录为空")
	}
	dest := filepath.Join(home, "Downloads", fmt.Sprintf("%s-%s.zip", name, time.Now().Format("20060102-150405")))
	if err := save.ExportWorld(filepath.Join(s.instances.GameDir(instanceID), "saves", dirName), dest); err != nil {
		return "", err
	}
	return dest, nil
}

// ImportWorld imports a zip into saves/.
func (s *LauncherService) ImportWorld(instanceID, zipPath string) (string, error) {
	if err := s.requireNotRunning(instanceID); err != nil {
		return "", err
	}
	if _, err := s.instances.Load(instanceID); err != nil {
		return "", err
	}
	return save.ImportWorld(zipPath, filepath.Join(s.instances.GameDir(instanceID), "saves"))
}

func (s *LauncherService) requireNotRunning(instanceID string) error {
	if s.InstanceProcess(instanceID).Running {
		return fmt.Errorf("游戏运行中，不能执行该操作")
	}
	return nil
}

func toBackupInfo(backup save.Backup) BackupInfo {
	return BackupInfo{Path: backup.Path, Kind: backup.Kind, Note: backup.Note, CreatedAt: backup.CreatedAt.Format(time.RFC3339), SizeBytes: backup.SizeBytes, SHA256: backup.SHA256}
}

func (s *LauncherService) autoBackup(instanceID string, inst *instance.Instance, report func(TaskProgress)) {
	if inst == nil || !inst.AutoBackup {
		return
	}
	report(TaskProgress{Stage: "备份存档", Message: "启动前自动备份"})
	backup, err := save.CreateBackup(filepath.Join(s.instances.GameDir(instanceID), "saves"), s.instances.BackupsDir(instanceID), "auto", "")
	if err != nil {
		report(TaskProgress{Stage: "备份存档", Message: "备份失败：" + err.Error()})
		return
	}
	_ = save.PruneAuto(s.instances.BackupsDir(instanceID), inst.BackupKeep)
	report(TaskProgress{Stage: "备份存档", Done: 1, Total: 1, Message: filepath.Base(backup.Path)})
}

// RuntimeSources returns the built-in Adoptium/Temurin JRE catalog.
func (s *LauncherService) RuntimeSources() []RuntimeSource {
	sources := runtime.Sources()
	out := make([]RuntimeSource, 0, len(sources))
	for _, source := range sources {
		out = append(out, RuntimeSource{
			ID: source.ID, Label: source.Label, Version: source.Version, Major: source.Major,
			Component: source.Component, Platform: source.Platform, URL: source.URL, MirrorURLs: source.MirrorURLs,
			Size: source.Size, SHA256: source.SHA256, Note: source.Note,
		})
	}
	return out
}

// InstallRuntimeSource downloads and installs one selected direct JRE.
func (s *LauncherService) InstallRuntimeSource(sourceID string) (string, error) {
	source, ok := runtime.FindSource(sourceID)
	if !ok {
		return "", fmt.Errorf("未知的运行时来源 %q", sourceID)
	}
	settings := s.GetSettings()
	snap, err := s.downloadSnapshot()
	if err != nil {
		return "", err
	}
	return s.tasks.Start("runtime", "", func(ctx context.Context, report func(TaskProgress)) error {
		report(TaskProgress{Stage: "下载运行时", Message: source.Label})
		dl := download.New(http.DefaultClient)
		dl.Concurrency = settings.Concurrency
		dl.Progress = func(p download.Progress) {
			report(TaskProgress{
				Stage: "下载运行时", Done: p.Done, Total: p.Total,
				BytesDone: p.BytesDone, BytesTotal: p.BytesTotal,
				Speed: download.FormatSpeed(p.SpeedBPS), ETA: download.FormatETA(p.ETA),
				Message: p.Current,
			})
		}
		_, err := runtime.InstallSourceWithSnapshot(ctx, source, filepath.Join(s.appDir(), "runtimes"), dl, snap)
		if err != nil {
			return err
		}
		report(TaskProgress{Stage: "完成", Done: 1, Total: 1, Message: source.Label + " 已安装"})
		return nil
	}), nil
}

// RemoveRuntime deletes a managed runtime component.
func (s *LauncherService) RemoveRuntime(component string) error {
	s.processMu.Lock()
	defer s.processMu.Unlock()
	for _, p := range s.processes {
		if p.Running() {
			return fmt.Errorf("游戏运行中，不能删除运行时")
		}
	}
	return runtime.RemoveRuntime(filepath.Join(s.appDir(), "runtimes"), component, runtime.HostPlatform())
}

// CancelTask cancels a running task.
func (s *LauncherService) CancelTask(taskID string) error { return s.tasks.Cancel(taskID) }

// RuntimeStatus reports locally installed managed runtimes.
func (s *LauncherService) RuntimeStatus() []RuntimeState {
	root := filepath.Join(s.appDir(), "runtimes")
	known := []struct {
		component string
		major     int
	}{
		{"jre-legacy", 8},
		{"java-runtime-gamma", 17},
		{"java-runtime-delta", 21},
		{"java-runtime-epsilon", 25},
	}
	out := make([]RuntimeState, 0, len(known))
	for _, item := range known {
		java := runtime.LocalJavaPath(root, item.component, runtime.HostPlatform(), "jre.bundle/Contents/Home/bin/java")
		state := RuntimeState{Component: item.component, Major: item.major, Platform: runtime.HostPlatform(), Status: "missing"}
		if runtime.IsExecutable(java) {
			state.Status = "ready"
			state.Path = java
			state.Source = "managed"
		}
		out = append(out, state)
	}
	return out
}

func (s *LauncherService) appDir() string {
	return supportDir()
}

func supportDir() string {
	support, err := appdir.SupportDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, "Library", "Application Support", appdir.LegacyName)
	}
	return support
}

func (s *LauncherService) javaForVersion(ctx context.Context, versionID string) (string, int, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", 0, err
	}
	minecraftDir := filepath.Join(home, ".minecraft")
	manifest, err := meta.FetchManifest(ctx, http.DefaultClient, filepath.Join(s.appDir(), "cache", "version_manifest_v2.json"), false)
	if err != nil {
		return "", 0, err
	}
	if _, ok := meta.FindSummary(manifest, versionID); !ok {
		return "", 0, fmt.Errorf("版本 %s 不在清单中", versionID)
	}
	version, err := meta.Resolve(versionID, func(id string) (*meta.VersionDetail, error) {
		sum, ok := meta.FindSummary(manifest, id)
		if !ok {
			return nil, fmt.Errorf("版本 %s 不在清单中", id)
		}
		return meta.FetchVersion(ctx, http.DefaultClient, sum.URL, meta.VersionCachePath(minecraftDir, id))
	})
	if err != nil {
		return "", 0, err
	}
	if version.JavaVersion == nil {
		return "jre-legacy", 8, nil
	}
	return version.JavaVersion.Component, version.JavaVersion.MajorVersion, nil
}

// resolveVersionForInstance prefers the locally imported version JSON so an
// offline import can be prepared and launched without fetching the manifest.
func (s *LauncherService) resolveVersionForInstance(ctx context.Context, snap source.Snapshot, versionID, minecraftDir string) (*meta.VersionDetail, error) {
	if version, err := meta.Resolve(versionID, func(id string) (*meta.VersionDetail, error) {
		return meta.LoadVersionDir(filepath.Join(minecraftDir, "versions"), id)
	}); err == nil {
		return version, nil
	}
	manifest, err := s.fetchManifest(ctx, snap)
	if err != nil {
		return nil, err
	}
	if _, ok := meta.FindSummary(manifest, versionID); !ok {
		return nil, fmt.Errorf("版本 %s 不在清单中", versionID)
	}
	return s.resolveVersion(ctx, snap, manifest, versionID, minecraftDir)
}

func (s *LauncherService) prepare(ctx context.Context, instanceID string, snap source.Snapshot, report func(TaskProgress)) error {
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	appDir := s.appDir()
	minecraftDir := filepath.Join(home, ".minecraft")
	report(TaskProgress{Stage: "解析版本", Message: inst.VersionID})
	version, err := s.resolveVersionForInstance(ctx, snap, inst.VersionID, minecraftDir)
	if err != nil {
		return err
	}
	env := meta.CurrentEnvironment()
	dirs := download.Dirs{
		MinecraftDir: minecraftDir,
		LibrariesDir: filepath.Join(minecraftDir, "libraries"),
		AssetsDir:    filepath.Join(minecraftDir, "assets"),
		VersionsDir:  filepath.Join(minecraftDir, "versions"),
	}
	files, err := download.PlanVersionWithResolver(version, env, dirs, snap)
	if err != nil {
		return err
	}
	if version.AssetIndex != nil {
		cache := filepath.Join(dirs.AssetsDir, "indexes", version.AssetIndex.ID+".json")
		doc, err := download.FetchAssetIndexWithResolver(ctx, http.DefaultClient, version.AssetIndex, cache, snap)
		if err != nil {
			return err
		}
		assets, err := download.PlanAssetsWithResolver(doc, dirs.AssetsDir, snap)
		if err != nil {
			return err
		}
		files = append(files, assets...)
	}

	major, component := 8, "jre-legacy"
	if version.JavaVersion != nil {
		major = version.JavaVersion.MajorVersion
		component = version.JavaVersion.Component
	}
	report(TaskProgress{Stage: "预取运行时", Message: component})
	settings := s.GetSettings()
	runtimeDL := download.New(http.DefaultClient)
	runtimeDL.Progress = func(p download.Progress) {
		report(TaskProgress{
			Stage: "运行时", Done: p.Done, Total: p.Total,
			BytesDone: p.BytesDone, BytesTotal: p.BytesTotal,
			Speed: download.FormatSpeed(p.SpeedBPS), ETA: download.FormatETA(p.ETA),
			Message: p.Current,
		})
	}
	resolved, err := runtime.Resolve(ctx, runtime.ResolveOptions{
		Component:    component,
		Major:        major,
		Platform:     runtime.HostPlatform(),
		RuntimesRoot: filepath.Join(appDir, "runtimes"),
		Client:       http.DefaultClient,
		Downloader:   runtimeDL,
		Snapshot:     snap,
	})
	if err != nil {
		return err
	}
	report(TaskProgress{Stage: "运行时", Message: resolved.Source + " · " + resolved.Path})

	dl := download.New(http.DefaultClient)
	dl.Concurrency = settings.Concurrency
	dl.Progress = func(p download.Progress) {
		report(TaskProgress{
			Stage: "下载资源", Done: p.Done, Total: p.Total,
			BytesDone: p.BytesDone, BytesTotal: p.BytesTotal,
			Speed: download.FormatSpeed(p.SpeedBPS), ETA: download.FormatETA(p.ETA),
			Message: p.Current,
		})
	}
	if err := dl.Download(ctx, files); err != nil {
		return err
	}
	report(TaskProgress{Stage: "完成", Done: len(files), Total: len(files), Message: "准备完成"})
	return nil
}

func toDTO(inst instance.Instance) Instance {
	return Instance{
		ID: inst.ID, Name: inst.Name, PlayerName: inst.PlayerName, VersionID: inst.VersionID, JavaPath: inst.JavaPath,
		MaxMemoryMB: inst.MaxMemoryMB, Status: "unknown", World: "新的世界",
		Icon: "grass", AutoBackup: inst.AutoBackup, BackupKeep: inst.BackupKeep,
	}
}
