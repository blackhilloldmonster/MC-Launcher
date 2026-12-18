package wails

import (
	"os"
	"path/filepath"
	"testing"

	"mc-launcher/internal/instance"
)

func TestInstanceGameSettingsRoundTrip(t *testing.T) {
	store, err := instance.NewStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst, err := store.Create(instance.Instance{Name: "Test", VersionID: "1.16.5", MaxMemoryMB: 1024, BackupKeep: 5})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.GameDir(inst.ID), "options.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("renderDistance:8\nunknown:keep\nkey_key.attack:key.mouse.left\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewLauncherService(store)
	got, err := svc.InstanceGameSettings(inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Exists || got.Values["renderDistance"] != "8" || len(got.Keybindings) != 1 {
		t.Fatalf("settings = %+v", got)
	}
	updated, err := svc.SaveInstanceGameSettings(inst.ID, map[string]string{"renderDistance": "12", "key_key.attack": "key.mouse.right"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Values["renderDistance"] != "12" || updated.Keybindings[0].Value != "key.mouse.right" {
		t.Fatalf("updated = %+v", updated)
	}
	data, _ := os.ReadFile(path)
	if string(data) == "" || !contains(string(data), "unknown:keep") {
		t.Fatalf("unknown key lost: %s", data)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatal(err)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
