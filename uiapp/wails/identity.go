package wails

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"mc-launcher/internal/identity"
	"mc-launcher/internal/skin"
)

// SkinInfo is the per-instance appearance state.
type SkinInfo struct {
	Enabled    bool   `json:"enabled"`
	Model      string `json:"model"`
	Character  string `json:"character,omitempty"`
	Outfit     string `json:"outfit,omitempty"`
	Preset     string `json:"preset,omitempty"`
	PackPath   string `json:"packPath"`
	PreviewURL string `json:"previewUrl,omitempty"`
}

// SkinPreset is a built-in character/outfit choice.
type SkinPreset struct {
	ID         string `json:"id"`
	Character  string `json:"character"`
	Outfit     string `json:"outfit"`
	Label      string `json:"label"`
	Model      string `json:"model"`
	PreviewURL string `json:"previewUrl"`
}

// SkinPresets lists Steve/Alex outfits available without a custom PNG.
func (s *LauncherService) SkinPresets() []SkinPreset {
	presets := skin.Presets()
	out := make([]SkinPreset, 0, len(presets))
	for _, p := range presets {
		out = append(out, SkinPreset{ID: p.ID, Character: p.Character, Outfit: p.Outfit, Label: p.Label, Model: p.Model, PreviewURL: p.PreviewURL})
	}
	return out
}

// ApplyInstanceSkinPreset installs a built-in Steve/Alex outfit.
func (s *LauncherService) ApplyInstanceSkinPreset(instanceID, presetID string) (SkinInfo, error) {
	if err := s.requireNotRunning(instanceID); err != nil {
		return SkinInfo{}, err
	}
	if s.tasks != nil && s.tasks.HasActive(instanceID) {
		return SkinInfo{}, fmt.Errorf("该实例有任务进行中，请先取消或等待完成")
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return SkinInfo{}, err
	}
	info, err := skin.ApplyPreset(s.instances.GameDir(inst.ID), inst.VersionID, presetID)
	if err != nil {
		return SkinInfo{}, err
	}
	return toSkinInfo(info), nil
}

// SaveInstancePlayerName updates only the instance player name.
func (s *LauncherService) SaveInstancePlayerName(instanceID, name string) (Instance, error) {
	name = strings.TrimSpace(name)
	if name != "" {
		if err := identity.ValidateName(name); err != nil {
			return Instance{}, err
		}
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return Instance{}, err
	}
	inst.PlayerName = name
	updated, err := s.instances.Update(*inst)
	if err != nil {
		return Instance{}, err
	}
	return toDTO(*updated), nil
}

// PreviewSkinFile validates a PNG and returns a rendered preview without
// writing a resource pack.
func (s *LauncherService) PreviewSkinFile(pngPath, model string) (SkinInfo, error) {
	data, err := os.ReadFile(pngPath)
	if err != nil {
		return SkinInfo{}, err
	}
	preview, err := skin.RenderPreview(data)
	if err != nil {
		return SkinInfo{}, fmt.Errorf("皮肤预览失败：%w", err)
	}
	character := "steve"
	if model == "slim" {
		character = "alex"
	}
	return SkinInfo{Enabled: false, Model: model, Character: character, Outfit: "custom", Preset: "custom", PreviewURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(preview)}, nil
}

// ChooseSkinFile opens the native PNG picker.
func (s *LauncherService) ChooseSkinFile() (string, error) {
	app := application.Get()
	if app == nil || app.Dialog == nil {
		return "", fmt.Errorf("文件选择器不可用")
	}
	selected, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		CanChooseFiles: true, ResolvesAliases: true,
		Title: "选择 64×64 或 64×32 PNG 皮肤", ButtonText: "使用此皮肤",
		Filters: []application.FileFilter{{DisplayName: "PNG 皮肤 (*.png)", Pattern: "*.png"}},
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(selected), nil
}

// InstanceSkin returns the current per-instance resource-pack skin.
func (s *LauncherService) InstanceSkin(instanceID string) (SkinInfo, error) {
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return SkinInfo{}, err
	}
	info, err := skin.Read(s.instances.GameDir(inst.ID), inst.VersionID)
	if err != nil {
		return SkinInfo{}, err
	}
	return toSkinInfo(info), nil
}

// SetInstanceSkin validates a PNG and installs an instance-local resource pack.
func (s *LauncherService) SetInstanceSkin(instanceID, pngPath, model string) (SkinInfo, error) {
	if err := s.requireNotRunning(instanceID); err != nil {
		return SkinInfo{}, err
	}
	if s.tasks != nil && s.tasks.HasActive(instanceID) {
		return SkinInfo{}, fmt.Errorf("该实例有任务进行中，请先取消或等待完成")
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return SkinInfo{}, err
	}
	info, err := skin.Write(s.instances.GameDir(inst.ID), inst.VersionID, pngPath, model)
	if err != nil {
		return SkinInfo{}, err
	}
	return toSkinInfo(info), nil
}

func toSkinInfo(info skin.Info) SkinInfo {
	return SkinInfo{Enabled: info.Enabled, Model: info.Model, Character: info.Character, Outfit: info.Outfit, Preset: info.Preset, PackPath: info.PackPath, PreviewURL: info.PreviewURL}
}
