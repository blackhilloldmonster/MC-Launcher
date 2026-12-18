// Package skin builds a per-instance resource pack that overrides the default
// Steve/Alex player textures. It does not provide Mojang account skins.
package skin

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"mc-launcher/internal/gameconfig"
)

const PackName = "mc-launcher-skin"

//go:embed presets/*.png
var presetFS embed.FS

type Info struct {
	Enabled    bool   `json:"enabled"`
	Model      string `json:"model"`
	Character  string `json:"character,omitempty"`
	Outfit     string `json:"outfit,omitempty"`
	Preset     string `json:"preset,omitempty"`
	PackPath   string `json:"packPath"`
	PreviewURL string `json:"previewUrl,omitempty"`
}

// Preset is one built-in character/outfit combination.
type Preset struct {
	ID         string `json:"id"`
	Character  string `json:"character"`
	Outfit     string `json:"outfit"`
	Label      string `json:"label"`
	Model      string `json:"model"`
	PreviewURL string `json:"previewUrl"`
}

var presetOrder = []string{
	"steve-default", "steve-zombie", "steve-boxer",
	"alex-default", "alex-zombie", "alex-boxer",
}

var presetLabels = map[string]string{
	"steve-default": "史蒂夫 · 默认", "steve-zombie": "史蒂夫 · 僵尸", "steve-boxer": "史蒂夫 · 拳击手",
	"alex-default": "阿历克斯 · 默认", "alex-zombie": "阿历克斯 · 僵尸", "alex-boxer": "阿历克斯 · 拳击手",
}

// Presets returns the built-in appearance choices.
func Presets() []Preset {
	out := make([]Preset, 0, len(presetOrder))
	for _, id := range presetOrder {
		data, err := presetFS.ReadFile("presets/" + id + ".png")
		if err != nil {
			continue
		}
		character := strings.SplitN(id, "-", 2)[0]
		outfit := strings.SplitN(id, "-", 2)[1]
		model := "classic"
		if character == "alex" {
			model = "slim"
		}
		out = append(out, Preset{
			ID: id, Character: character, Outfit: outfit, Label: presetLabels[id], Model: model,
			PreviewURL: previewDataURL(data),
		})
	}
	return out
}

// ApplyPreset installs one built-in character/outfit pack.
func ApplyPreset(gameDir, versionID, presetID string) (Info, error) {
	data, err := presetFS.ReadFile("presets/" + presetID + ".png")
	if err != nil {
		return Info{}, fmt.Errorf("unknown skin preset %q", presetID)
	}
	parts := strings.SplitN(presetID, "-", 2)
	if len(parts) != 2 {
		return Info{}, fmt.Errorf("invalid preset id %q", presetID)
	}
	character, outfit := parts[0], parts[1]
	model := "classic"
	if character == "alex" {
		model = "slim"
	}
	return writePack(gameDir, versionID, data, model, character, outfit, presetID)
}

// Write validates a custom PNG and writes an instance-local resource pack.
func Write(gameDir, versionID, pngPath, model string) (Info, error) {
	if model != "slim" && model != "classic" {
		return Info{}, fmt.Errorf("skin model must be classic or slim")
	}
	data, err := os.ReadFile(pngPath)
	if err != nil {
		return Info{}, err
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return Info{}, fmt.Errorf("skin must be a valid PNG: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return Info{}, err
	}
	bounds := img.Bounds()
	if bounds.Dx() != 64 || (bounds.Dy() != 64 && bounds.Dy() != 32) {
		return Info{}, fmt.Errorf("skin must be 64x64 or 64x32, got %dx%d", bounds.Dx(), bounds.Dy())
	}
	character := "steve"
	if model == "slim" {
		character = "alex"
	}
	return writePack(gameDir, versionID, data, model, character, "custom", "custom")
}

// Read returns the existing pack state without modifying it.
func Read(gameDir, versionID string) (Info, error) {
	packDir := filepath.Join(gameDir, "resourcepacks", PackName)
	metaPath := filepath.Join(packDir, "mc-launcher-skin.json")
	if data, err := os.ReadFile(metaPath); err == nil {
		var meta Info
		if json.Unmarshal(data, &meta) == nil {
			meta.Enabled = true
			meta.PackPath = packDir
			texture := filepath.Join(packDir, "assets", "minecraft", "textures", "entity", "player", "wide", "steve.png")
			if meta.Model == "slim" {
				texture = filepath.Join(packDir, "assets", "minecraft", "textures", "entity", "player", "slim", "alex.png")
			}
			if raw, err := os.ReadFile(texture); err == nil {
				meta.PreviewURL = previewDataURL(raw)
			}
			return meta, nil
		}
	}
	model := "classic"
	texture := filepath.Join(packDir, "assets", "minecraft", "textures", "entity", "player", "wide", "steve.png")
	if _, err := os.Stat(texture); err != nil {
		texture = filepath.Join(packDir, "assets", "minecraft", "textures", "entity", "player", "slim", "alex.png")
		model = "slim"
	}
	data, err := os.ReadFile(texture)
	if err != nil {
		return Info{Enabled: false, Model: model, PackPath: packDir}, nil
	}
	character := "alex"
	if model == "classic" {
		character = "steve"
	}
	return Info{Enabled: true, Model: model, Character: character, Outfit: "custom", Preset: "custom", PackPath: packDir, PreviewURL: previewDataURL(data)}, nil
}

func writePack(gameDir, versionID string, data []byte, model, character, outfit, preset string) (Info, error) {
	packDir := filepath.Join(gameDir, "resourcepacks", PackName)
	texture := "assets/minecraft/textures/entity/player/wide/steve.png"
	legacy := "assets/minecraft/textures/entity/steve.png"
	if model == "slim" {
		texture = "assets/minecraft/textures/entity/player/slim/alex.png"
		legacy = "assets/minecraft/textures/entity/alex.png"
	}
	for _, rel := range []string{texture, legacy} {
		path := filepath.Join(packDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return Info{}, err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return Info{}, err
		}
	}
	meta := map[string]any{
		"pack": map[string]any{
			"pack_format": packFormat(versionID),
			"description": "MC-Launcher per-instance skin",
		},
	}
	metaData, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(packDir, "pack.mcmeta"), append(metaData, '\n'), 0o644); err != nil {
		return Info{}, err
	}
	info := Info{
		Enabled: true, Model: model, Character: character, Outfit: outfit, Preset: preset,
		PackPath: packDir, PreviewURL: previewDataURL(data),
	}
	infoData, _ := json.MarshalIndent(info, "", "  ")
	if err := os.WriteFile(filepath.Join(packDir, "mc-launcher-skin.json"), append(infoData, '\n'), 0o644); err != nil {
		return Info{}, err
	}
	if err := enable(gameDir); err != nil {
		return Info{}, err
	}
	return info, nil
}

func enable(gameDir string) error {
	path := filepath.Join(gameDir, "options.txt")
	doc, err := gameconfig.Load(path)
	if err != nil {
		return err
	}
	packID := "file/" + PackName
	raw := doc.Key("resourcePacks")
	var packs []string
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &packs)
	}
	if len(packs) == 0 {
		packs = []string{"vanilla"}
	}
	found := false
	for _, item := range packs {
		if item == packID {
			found = true
			break
		}
	}
	if !found {
		packs = append(packs, packID)
	}
	encoded, _ := json.Marshal(packs)
	if err := doc.Set("resourcePacks", string(encoded)); err != nil {
		return err
	}
	incompatible := doc.Key("incompatibleResourcePacks")
	var incompatiblePacks []string
	if incompatible != "" {
		_ = json.Unmarshal([]byte(incompatible), &incompatiblePacks)
	}
	incompatibleFound := false
	for _, item := range incompatiblePacks {
		if item == packID {
			incompatibleFound = true
			break
		}
	}
	if !incompatibleFound {
		incompatiblePacks = append(incompatiblePacks, packID)
	}
	encodedIncompatible, _ := json.Marshal(incompatiblePacks)
	if err := doc.Set("incompatibleResourcePacks", string(encodedIncompatible)); err != nil {
		return err
	}
	return doc.Save()
}

func previewDataURL(data []byte) string {
	preview, err := RenderPreview(data)
	if err != nil {
		preview = data
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(preview)
}

func packFormat(versionID string) int {
	switch versionID {
	case "1.12.2":
		return 3
	case "1.16.5":
		return 6
	case "1.20.4":
		return 22
	default:
		return 75
	}
}

// Ensure image/png is linked even when callers only use Read.
var _ = image.Rect
