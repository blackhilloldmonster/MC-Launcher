package wails

import (
	"os"
	"path/filepath"
	"testing"

	"mc-launcher/internal/controller"
	"mc-launcher/internal/instance"
)

func TestControllerProfileAndModDetection(t *testing.T) {
	store, err := instance.NewStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst, err := store.Create(instance.Instance{Name: "Test", VersionID: "1.16.5", MaxMemoryMB: 1024, BackupKeep: 5})
	if err != nil {
		t.Fatal(err)
	}
	mods := filepath.Join(store.GameDir(inst.ID), "mods")
	if err := os.MkdirAll(mods, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mods, "midnightcontrols-1.0.jar"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewLauncherService(store)
	status, err := svc.ControllerModStatus(inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status.ControllerMod != "MidnightControls" || len(status.Mods) != 1 {
		t.Fatalf("status = %+v", status)
	}
	profile := controller.Default("Xbox Wireless Controller")
	input := ControllerProfile{Device: profile.Device, Bindings: profile.Bindings}
	got, err := svc.SaveInstanceControllerProfile(inst.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bindings["jump"] != "button.a" {
		t.Fatalf("profile = %+v", got)
	}
	path, err := svc.ExportControllerProfile(inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
