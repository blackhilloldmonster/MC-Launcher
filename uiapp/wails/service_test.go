package wails

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mc-launcher/internal/instance"
	"mc-launcher/internal/source"
)

func newTestStore(t *testing.T) (*instance.Store, error) {
	t.Helper()
	return instance.NewStore(t.TempDir(), t.TempDir())
}

func TestServicePingAndSettings(t *testing.T) {
	s := NewLauncherService(nil)
	s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	if got := s.Ping(); got != "pong" {
		t.Fatalf("Ping = %q", got)
	}
	if got := s.ListInstances(); len(got) != 0 {
		t.Fatalf("ListInstances = %d, want 0", len(got))
	}
	settings := s.GetSettings()
	if settings.PlayerName != "Steve" || settings.Concurrency != 8 {
		t.Fatalf("unexpected settings: %+v", settings)
	}
	if !settings.FirstRun {
		t.Fatal("missing settings file should set FirstRun")
	}
	if settings.PlayerUUID == "" {
		t.Fatal("PlayerUUID should be derived from PlayerName")
	}
	if settings.DownloadSource != "auto" {
		t.Fatalf("default download source = %q", settings.DownloadSource)
	}
}

func TestSettingsPersist(t *testing.T) {
	s := NewLauncherService(nil)
	s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	saved, err := s.SaveSettings(Settings{
		PlayerName:    "Alex_01",
		Concurrency:   6,
		LogKeep:       12,
		Theme:         "light",
		TrayIconStyle: "mono",
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if saved.FirstRun || saved.PlayerUUID == "" {
		t.Fatalf("saved settings should be onboarded with UUID: %+v", saved)
	}
	loaded := s.GetSettings()
	if loaded.PlayerName != "Alex_01" || loaded.Concurrency != 6 || loaded.LogKeep != 12 || loaded.Theme != "light" || loaded.TrayIconStyle != "mono" || loaded.DownloadSource != "auto" {
		t.Fatalf("loaded settings = %+v", loaded)
	}
	if loaded.FirstRun || loaded.PlayerUUID != saved.PlayerUUID {
		t.Fatalf("loaded onboarding/UUID mismatch: %+v", loaded)
	}
}

func TestSettingsDropsLegacyOSS(t *testing.T) {
	s := NewLauncherService(nil)
	s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	legacy := `{"playerName":"Steve","ossBaseUrl":"http://127.0.0.1:8090","concurrency":8,"logKeep":10,"theme":"system"}`
	if err := os.WriteFile(s.settingsPath, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded := s.GetSettings()
	if loaded.PlayerName != "Steve" || loaded.Concurrency != 8 {
		t.Fatalf("unexpected settings: %+v", loaded)
	}
	if _, err := s.SaveSettings(loaded); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "ossBaseUrl") {
		t.Fatalf("legacy OSS field should not be written: %s", data)
	}
}

func TestParseResolution(t *testing.T) {
	cases := map[string][2]int{
		"1280x720": {1280, 720},
		"":         {0, 0},
		"bad":      {0, 0},
	}
	for input, want := range cases {
		w, h := parseResolution(input)
		if w != want[0] || h != want[1] {
			t.Fatalf("parseResolution(%q) = %d,%d, want %v", input, w, h, want)
		}
	}
}

func TestInstanceProcessInitial(t *testing.T) {
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLauncherService(store)
	state := s.InstanceProcess("missing")
	if state.Running || state.Finished || state.PID != 0 {
		t.Fatalf("unexpected initial state: %+v", state)
	}
	if logs := s.LogTail("missing", 10); len(logs) != 0 {
		t.Fatalf("LogTail missing = %#v", logs)
	}
}

func TestSettingsValidation(t *testing.T) {
	s := NewLauncherService(nil)
	s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	base := Settings{PlayerName: "Steve", Concurrency: 8, LogKeep: 10, Theme: "system"}
	cases := []Settings{
		{PlayerName: "x", Concurrency: 8, LogKeep: 10, Theme: "system"},
		{PlayerName: "Steve", Concurrency: 0, LogKeep: 10, Theme: "system"},
		{PlayerName: "Steve", Concurrency: 8, LogKeep: 0, Theme: "system"},
		{PlayerName: "Steve", Concurrency: 8, LogKeep: 10, Theme: "blue"},
		{PlayerName: "Steve", Concurrency: 8, LogKeep: 10, Theme: "system", TrayIconStyle: "blue"},
		{PlayerName: "Steve", Concurrency: 8, LogKeep: 10, Theme: "system", DownloadSource: "bogus"},
	}
	for i, input := range cases {
		if _, err := s.SaveSettings(input); err == nil {
			t.Fatalf("case %d: expected validation error", i)
		}
	}
	if _, err := s.SaveSettings(base); err != nil {
		t.Fatalf("valid settings rejected: %v", err)
	}
}

func TestServiceInstanceCRUD(t *testing.T) {
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLauncherService(store)

	created, err := s.CreateInstance(InstanceInput{
		Name:        "生存 1.16.5",
		VersionID:   "1.16.5",
		MaxMemoryMB: 2048,
		AutoBackup:  true,
		BackupKeep:  5,
	})
	if err != nil {
		t.Fatalf("CreateInstance: %v", err)
	}
	if created.ID == "" || created.Name != "生存 1.16.5" {
		t.Fatalf("unexpected created instance: %+v", created)
	}

	list := s.ListInstances()
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("ListInstances = %+v", list)
	}

	created.Name = "创造 1.16.5"
	updated, err := s.UpdateInstance(created)
	if err != nil {
		t.Fatalf("UpdateInstance: %v", err)
	}
	if updated.Name != "创造 1.16.5" {
		t.Fatalf("updated name = %q", updated.Name)
	}

	if err := s.DeleteInstance(created.ID, false); err != nil {
		t.Fatalf("DeleteInstance: %v", err)
	}
	if list := s.ListInstances(); len(list) != 0 {
		t.Fatalf("after delete ListInstances = %+v", list)
	}
}

func TestServiceDeleteInstanceWithData(t *testing.T) {
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLauncherService(store)
	keep, err := s.CreateInstance(InstanceInput{Name: "保留", VersionID: "1.20.4", MaxMemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	remove, err := s.CreateInstance(InstanceInput{Name: "彻底删除", VersionID: "1.20.4", MaxMemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(store.GameDir(remove.ID), "saves", "World", "level.dat")
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteInstance(remove.ID, true); err != nil {
		t.Fatalf("DeleteInstance(deleteData=true): %v", err)
	}
	if _, err := os.Stat(store.InstanceRoot(remove.ID)); !os.IsNotExist(err) {
		t.Fatal("instance root should be removed")
	}
	if _, err := os.Stat(store.InstanceRoot(keep.ID)); err != nil {
		t.Fatalf("other instance should remain: %v", err)
	}
}

func TestServiceDeleteRejectsActiveTask(t *testing.T) {
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLauncherService(store)
	created, err := s.CreateInstance(InstanceInput{Name: "任务中", VersionID: "1.20.4", MaxMemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	taskID := s.tasks.Start("prepare", created.ID, func(ctx context.Context, _ func(TaskProgress)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	<-started
	if err := s.DeleteInstance(created.ID, false); err == nil {
		t.Fatal("delete should be rejected while a task is active")
	}
	if err := s.tasks.Cancel(taskID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.tasks.HasActive(created.ID) {
		if time.Now().After(deadline) {
			t.Fatal("task did not stop")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := s.DeleteInstance(created.ID, false); err != nil {
		t.Fatalf("delete after task stop: %v", err)
	}
}

func TestServiceRejectsInvalidInput(t *testing.T) {
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLauncherService(store)
	if _, err := s.CreateInstance(InstanceInput{Name: "x", VersionID: "1.16.5", MaxMemoryMB: 100}); err == nil {
		t.Fatal("expected memory validation error")
	}
	if _, err := s.CreateInstance(InstanceInput{Name: "x", VersionID: "", MaxMemoryMB: 2048}); err == nil {
		t.Fatal("expected version validation error")
	}
}

func TestPrefetchRuntimeWithoutOSSSource(t *testing.T) {
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLauncherService(store)
	s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	created, err := s.CreateInstance(InstanceInput{Name: "prefetch", VersionID: "1.16.5", MaxMemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.PrefetchRuntime(created.ID)
	if err != nil {
		t.Fatalf("PrefetchRuntime: %v", err)
	}
	if id != "" {
		t.Fatalf("task id = %q, want empty when OSS is not configured", id)
	}
}

func TestPrepareRequiresInstance(t *testing.T) {
	s := NewLauncherService(nil)
	if _, err := s.Prepare("missing"); err == nil {
		t.Fatal("expected error for nil store")
	}
}

func TestSaveServiceEmptyInstance(t *testing.T) {
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLauncherService(store)
	created, err := s.CreateInstance(InstanceInput{Name: "saves", VersionID: "1.16.5", MaxMemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	worlds, err := s.ListWorlds(created.ID)
	if err != nil || len(worlds) != 0 {
		t.Fatalf("worlds = %+v err=%v", worlds, err)
	}
	if _, err := s.CreateBackup(created.ID, "test"); err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	backups, err := s.ListBackups(created.ID)
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %+v err=%v", backups, err)
	}
	if backups[0].Kind != "manual" {
		t.Fatalf("kind = %q", backups[0].Kind)
	}
}

func TestRuntimeSources(t *testing.T) {
	s := NewLauncherService(nil)
	sources := s.RuntimeSources()
	if len(sources) != 7 {
		t.Fatalf("sources = %d, want 7", len(sources))
	}
	for _, source := range sources {
		if source.ID == "" || source.Component == "" || source.URL == "" || source.SHA256 == "" {
			t.Fatalf("incomplete source: %+v", source)
		}
		if len(source.MirrorURLs) == 0 {
			t.Fatalf("source has no domestic mirror: %+v", source)
		}
	}
}

func TestDownloadSnapshotFromSettings(t *testing.T) {
	s := NewLauncherService(nil)
	s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	if _, err := s.SaveSettings(Settings{PlayerName: "Steve", Concurrency: 8, LogKeep: 10, Theme: "system", DownloadSource: "official"}); err != nil {
		t.Fatal(err)
	}
	snap, err := s.downloadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snap.ID != source.Official || snap.Primary.ID != source.Official || len(snap.Fallbacks) != 0 {
		t.Fatalf("snapshot = %+v", snap)
	}
}
