package appdir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureDirMigratesLegacy(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, LegacyName)
	if err := os.MkdirAll(filepath.Join(legacy, "instances"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "settings.json"), []byte(`{"playerName":"Steve"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := EnsureDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(base, Name) {
		t.Fatalf("got %q, want %q", got, filepath.Join(base, Name))
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy directory should be moved: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(got, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"playerName":"Steve"}` {
		t.Fatalf("unexpected migrated settings: %s", data)
	}
}

func TestEnsureDirKeepsPrimary(t *testing.T) {
	base := t.TempDir()
	primary := filepath.Join(base, Name)
	legacy := filepath.Join(base, LegacyName)
	if err := os.MkdirAll(primary, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := EnsureDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if got != primary {
		t.Fatalf("got %q, want %q", got, primary)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("legacy should be left untouched when primary exists: %v", err)
	}
}
