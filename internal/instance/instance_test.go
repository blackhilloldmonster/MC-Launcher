package instance

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCreateListUpdateDelete(t *testing.T) {
	root := t.TempDir()
	trash := t.TempDir()
	store, err := NewStore(root, trash)
	if err != nil {
		t.Fatal(err)
	}
	created, err := store.Create(Instance{
		Name: "生存 1.20.4", VersionID: "1.20.4", MaxMemoryMB: 2048, BackupKeep: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.CreatedAt.IsZero() {
		t.Fatalf("created = %+v", created)
	}
	for _, dir := range []string{store.GameDir(created.ID), store.BackupsDir(created.ID), store.LogsDir(created.ID)} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("missing %s: %v", dir, err)
		}
	}
	list, err := store.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %d, %v", len(list), err)
	}
	created.Name = "改名"
	created.MaxMemoryMB = 3072
	updated, err := store.Update(*created)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "改名" || updated.MaxMemoryMB != 3072 || !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("updated = %+v", updated)
	}
	saves := filepath.Join(store.GameDir(created.ID), "saves", "World")
	if err := os.MkdirAll(saves, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saves, "level.dat"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.InstanceRoot(created.ID)); !os.IsNotExist(err) {
		t.Fatal("instance root should be moved")
	}
	entries, err := os.ReadDir(trash)
	if err != nil || len(entries) == 0 {
		t.Fatalf("trash entries = %d, %v", len(entries), err)
	}
	backups, err := os.ReadDir(filepath.Join(trash, entries[0].Name(), "backups"))
	if err != nil || len(backups) == 0 {
		t.Fatalf("deleted backup missing: %v", err)
	}
}

func TestDeletePermanently(t *testing.T) {
	root := t.TempDir()
	trash := t.TempDir()
	store, err := NewStore(root, trash)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := store.Create(Instance{Name: "保留", VersionID: "1.20.4", MaxMemoryMB: 2048, BackupKeep: 5})
	if err != nil {
		t.Fatal(err)
	}
	remove, err := store.Create(Instance{Name: "彻底删除", VersionID: "1.20.4", MaxMemoryMB: 2048, BackupKeep: 5})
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
	shared := filepath.Join(root, "shared-resource.txt")
	if err := os.WriteFile(shared, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := store.DeletePermanently(remove.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.InstanceRoot(remove.ID)); !os.IsNotExist(err) {
		t.Fatal("instance root should be removed")
	}
	if _, err := os.Stat(shared); err != nil {
		t.Fatalf("shared resource should remain: %v", err)
	}
	if _, err := os.Stat(store.InstanceRoot(keep.ID)); err != nil {
		t.Fatalf("other instance should remain: %v", err)
	}
	entries, err := os.ReadDir(trash)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("permanent delete must not write to Trash: %d entries", len(entries))
	}
	for _, id := range []string{"", ".", "..", "a/b", `a\b`} {
		if err := store.DeletePermanently(id); err == nil {
			t.Fatalf("DeletePermanently(%q) should fail", id)
		}
	}
}

func TestValidate(t *testing.T) {
	valid := Instance{Name: "ok", VersionID: "1.20.4", MaxMemoryMB: 2048, BackupKeep: 5}
	if err := Validate(&valid); err != nil {
		t.Fatal(err)
	}
	invalid := []Instance{
		{Name: "", VersionID: "1.20.4", MaxMemoryMB: 2048, BackupKeep: 5},
		{Name: "ok", VersionID: "", MaxMemoryMB: 2048, BackupKeep: 5},
		{Name: "ok", VersionID: "1.20.4", MaxMemoryMB: 100, BackupKeep: 5},
		{Name: "ok", VersionID: "1.20.4", MaxMemoryMB: 8192, BackupKeep: 5},
		{Name: "ok", VersionID: "1.20.4", MaxMemoryMB: 2048, BackupKeep: 5, Resolution: "bad"},
	}
	for i := range invalid {
		if err := Validate(&invalid[i]); err == nil {
			t.Fatalf("case %d should fail", i)
		}
	}
}

func TestUpdateMissing(t *testing.T) {
	store, _ := NewStore(t.TempDir(), t.TempDir())
	if _, err := store.Update(Instance{ID: "missing", Name: "x", VersionID: "1.20.4", MaxMemoryMB: 2048, BackupKeep: 5, CreatedAt: time.Now()}); err == nil {
		t.Fatal("expected missing error")
	}
}
