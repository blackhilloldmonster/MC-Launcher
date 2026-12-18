package wails

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"mc-launcher/internal/gameconfig"
)

// GameSettings is the per-instance options.txt view exposed to the UI.
type GameSettings struct {
	InstanceID  string            `json:"instanceId"`
	Path        string            `json:"path"`
	Exists      bool              `json:"exists"`
	Values      map[string]string `json:"values"`
	Keybindings []KeyBinding      `json:"keybindings"`
}

// KeyBinding is one Minecraft keyboard binding.
type KeyBinding struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// InstanceGameSettings reads the instance options.txt without modifying it.
func (s *LauncherService) InstanceGameSettings(instanceID string) (GameSettings, error) {
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return GameSettings{}, err
	}
	path := filepath.Join(s.instances.GameDir(inst.ID), "options.txt")
	doc, err := gameconfig.Load(path)
	if err != nil {
		return GameSettings{}, err
	}
	_, statErr := os.Stat(path)
	out := GameSettings{
		InstanceID: inst.ID,
		Path:       path,
		Exists:     statErr == nil,
		Values:     doc.Values(),
	}
	for key, value := range out.Values {
		if len(key) > 4 && key[:4] == "key_" {
			out.Keybindings = append(out.Keybindings, KeyBinding{Key: key, Value: value})
		}
	}
	sort.Slice(out.Keybindings, func(i, j int) bool { return out.Keybindings[i].Key < out.Keybindings[j].Key })
	return out, nil
}

// SaveInstanceGameSettings updates allowed options.txt keys. The game must be
// stopped; options.txt.bak is kept by the gameconfig package.
func (s *LauncherService) SaveInstanceGameSettings(instanceID string, values map[string]string) (GameSettings, error) {
	if err := s.requireNotRunning(instanceID); err != nil {
		return GameSettings{}, err
	}
	if s.tasks != nil && s.tasks.HasActive(instanceID) {
		return GameSettings{}, fmt.Errorf("该实例有任务进行中，请先取消或等待完成")
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return GameSettings{}, err
	}
	path := filepath.Join(s.instances.GameDir(inst.ID), "options.txt")
	doc, err := gameconfig.Load(path)
	if err != nil {
		return GameSettings{}, err
	}
	if err := doc.SetMany(values); err != nil {
		return GameSettings{}, err
	}
	if err := doc.Save(); err != nil {
		return GameSettings{}, err
	}
	return s.InstanceGameSettings(inst.ID)
}
