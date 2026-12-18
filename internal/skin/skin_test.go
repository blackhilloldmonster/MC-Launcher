package skin

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteSkinAndEnablePack(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "skin.png")
	writePNG(t, src, 64, 64)
	info, err := Write(filepath.Join(dir, "game"), "1.16.5", src, "slim")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Enabled || info.Model != "slim" {
		t.Fatalf("info = %+v", info)
	}
	if _, err := os.Stat(filepath.Join(info.PackPath, "assets", "minecraft", "textures", "entity", "player", "slim", "alex.png")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "game", "options.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "mc-launcher-skin") {
		t.Fatalf("options = %s", data)
	}
}

func TestRejectInvalidSkin(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "skin.png")
	writePNG(t, src, 32, 32)
	if _, err := Write(filepath.Join(dir, "game"), "1.16.5", src, "classic"); err == nil {
		t.Fatal("invalid size should fail")
	}
}

func TestPresetsAndApply(t *testing.T) {
	presets := Presets()
	if len(presets) != 6 {
		t.Fatalf("presets = %d", len(presets))
	}
	dir := t.TempDir()
	info, err := ApplyPreset(filepath.Join(dir, "game"), "1.16.5", "alex-zombie")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Enabled || info.Character != "alex" || info.Outfit != "zombie" || info.Model != "slim" {
		t.Fatalf("info = %+v", info)
	}
	read, err := Read(filepath.Join(dir, "game"), "1.16.5")
	if err != nil || read.Preset != "alex-zombie" || read.Character != "alex" {
		t.Fatalf("read = %+v, err = %v", read, err)
	}
}

func TestRenderPreviewFromPreset(t *testing.T) {
	data, err := presetFS.ReadFile("presets/steve-default.png")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := RenderPreview(data)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(preview))
	if err != nil || cfg.Width != 160 || cfg.Height != 240 {
		t.Fatalf("preview = %dx%d, err=%v", cfg.Width, cfg.Height, err)
	}
}
