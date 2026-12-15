package save

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestScanAndRenameWorld(t *testing.T) {
	saves := t.TempDir()
	worldDir := filepath.Join(saves, "World1")
	if err := os.MkdirAll(filepath.Join(worldDir, "region"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLevelFixture(t, filepath.Join(worldDir, "level.dat"), Tag{Type: TagString, Value: "河谷镇"})
	if err := os.WriteFile(filepath.Join(worldDir, "region", "r.0.0.mca"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	worlds, err := ScanWorlds(saves)
	if err != nil {
		t.Fatal(err)
	}
	if len(worlds) != 1 || worlds[0].Name != "河谷镇" || worlds[0].SizeBytes == 0 {
		t.Fatalf("worlds = %+v", worlds)
	}
	if err := RenameWorld(saves, "World1", "New Name"); err != nil {
		t.Fatal(err)
	}
	level, err := ReadLevel(filepath.Join(worldDir, "level.dat"))
	if err != nil || level.Name != "New Name" {
		t.Fatalf("level = %+v err=%v", level, err)
	}
	trash := t.TempDir()
	target, err := DeleteWorld(saves, "World1", trash)
	if err != nil || target == "" {
		t.Fatalf("DeleteWorld = %q, %v", target, err)
	}
	if _, err := os.Stat(filepath.Join(target, "level.dat")); err != nil {
		t.Fatalf("deleted world missing in trash: %v", err)
	}
}

func TestBackupRestoreAndPrune(t *testing.T) {
	saves := t.TempDir()
	backups := t.TempDir()
	world := filepath.Join(saves, "W")
	if err := os.MkdirAll(world, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLevelFixture(t, filepath.Join(world, "level.dat"), Tag{Type: TagString, Value: "Before"})
	if _, err := CreateBackup(saves, backups, "auto", ""); err != nil {
		t.Fatal(err)
	}
	if err := WriteLevelName(filepath.Join(world, "level.dat"), "After"); err != nil {
		t.Fatal(err)
	}
	list, err := ListBackups(backups)
	if err != nil || len(list) != 1 {
		t.Fatalf("backups = %+v err=%v", list, err)
	}
	if err := Restore(list[0].Path, saves, backups); err != nil {
		t.Fatal(err)
	}
	level, err := ReadLevel(filepath.Join(saves, "W", "level.dat"))
	if err != nil || level.Name != "Before" {
		t.Fatalf("restored level = %+v err=%v", level, err)
	}
	for i := 0; i < 3; i++ {
		if _, err := CreateBackup(saves, backups, "auto", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := PruneAuto(backups, 2); err != nil {
		t.Fatal(err)
	}
	list, err = ListBackups(backups)
	if err != nil {
		t.Fatal(err)
	}
	auto := 0
	for _, b := range list {
		if b.Kind == "auto" {
			auto++
		}
	}
	if auto != 2 {
		t.Fatalf("auto backups = %d, want 2", auto)
	}
}

func TestExportImportWorld(t *testing.T) {
	saves := t.TempDir()
	world := filepath.Join(saves, "ExportMe")
	if err := os.MkdirAll(world, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLevelFixture(t, filepath.Join(world, "level.dat"), Tag{Type: TagString, Value: "Exported"})
	zipPath := filepath.Join(t.TempDir(), "ExportMe.zip")
	if err := ExportWorld(world, zipPath); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	target, err := ImportWorld(zipPath, dest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "level.dat")); err != nil {
		t.Fatalf("imported level.dat missing: %v", err)
	}
}

func TestImportRejectsZipSlip(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "evil.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../evil/level.dat")
	_, _ = w.Write([]byte("bad"))
	_ = zw.Close()
	_ = f.Close()
	if _, err := ImportWorld(zipPath, t.TempDir()); err == nil {
		t.Fatal("expected zip-slip error")
	}
}

func TestRecoverInterruptedRestore(t *testing.T) {
	base := t.TempDir()
	saves := filepath.Join(base, "saves")
	old := saves + ".old-test"
	backups := filepath.Join(base, "backups")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLevelFixture(t, filepath.Join(old, "level.dat"), Tag{Type: TagString, Value: "Recovered"})
	if err := os.MkdirAll(backups, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := `{"saves":"` + saves + `","old":"` + old + `"}`
	if err := os.WriteFile(filepath.Join(backups, ".restore-test.json"), []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RecoverRestore(saves, backups); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(saves, "level.dat")); err != nil {
		t.Fatalf("restored saves missing: %v", err)
	}
}
