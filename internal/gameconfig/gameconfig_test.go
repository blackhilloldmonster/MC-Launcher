package gameconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSetSavePreservesUnknownKeysAndBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "options.txt")
	original := "version:3465\nunknownSetting:keep-me\nkey_key.attack:key.mouse.left\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Key("unknownSetting") != "keep-me" {
		t.Fatalf("unknown key = %q", doc.Key("unknownSetting"))
	}
	if err := doc.Set("renderDistance", "12"); err != nil {
		t.Fatal(err)
	}
	if err := doc.Set("key_key.attack", "key.mouse.right"); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"unknownSetting:keep-me", "renderDistance:12", "key_key.attack:key.mouse.right"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	backup, err := os.ReadFile(path + ".bak")
	if err != nil || string(backup) != original {
		t.Fatalf("backup = %q, %v", backup, err)
	}
}

func TestSetRejectsUnknownAndNewlines(t *testing.T) {
	doc, err := Load(filepath.Join(t.TempDir(), "options.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Set("notARealSetting", "1"); err == nil {
		t.Fatal("unknown key should be rejected")
	}
	if err := doc.Set("renderDistance", "1\n2"); err == nil {
		t.Fatal("newline should be rejected")
	}
	if err := doc.Set("key_bad\nkey", "x"); err == nil {
		t.Fatal("invalid key should be rejected")
	}
}

func TestSetUpdatesDuplicateLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "options.txt")
	if err := os.WriteFile(path, []byte("renderDistance:4\nrenderDistance:6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Set("renderDistance", "8"); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if got := strings.Count(string(data), "renderDistance:8"); got != 2 {
		t.Fatalf("duplicate update = %d, content:\n%s", got, data)
	}
}
