package main

import (
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildManifest(t *testing.T) {
	dir := t.TempDir()
	arm := filepath.Join(dir, "MC-Launcher-1.2.3-darwin-arm64.zip")
	intel := filepath.Join(dir, "MC-Launcher-1.2.3-darwin-amd64.zip")
	if err := os.WriteFile(arm, []byte("arm"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(intel, []byte("intel"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := buildManifest("v1.2.3", "https://cdn.example.com/mcl/", "stable", []string{intel, arm})
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.2.3" || m.SchemaVersion != 1 || len(m.Artifacts) != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	if m.Artifacts[0].Arch != "amd64" || m.Artifacts[1].Arch != "arm64" {
		t.Fatalf("artifacts = %+v", m.Artifacts)
	}
	want := base64.StdEncoding.EncodeToString(func() []byte { s := sha256.Sum256([]byte("arm")); return s[:] }())
	if m.Artifacts[1].Digest != want || m.Artifacts[1].Size != 3 {
		t.Fatalf("arm artifact = %+v", m.Artifacts[1])
	}
	if m.Artifacts[1].URL != "https://cdn.example.com/mcl/MC-Launcher-1.2.3-darwin-arm64.zip" {
		t.Fatalf("url = %s", m.Artifacts[1].URL)
	}
}

func TestBuildManifestRejectsUnknownArch(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "MC-Launcher.zip")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := buildManifest("1.2.3", "https://cdn.example.com", "stable", []string{p}); err == nil {
		t.Fatal("unknown arch should be rejected")
	}
}
