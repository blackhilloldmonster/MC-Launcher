package wails

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mc-launcher/internal/controller"
	"mc-launcher/internal/meta"
)

// ControllerInfo is a connected macOS game controller.
type ControllerInfo struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Battery   string `json:"battery,omitempty"`
}

// ControllerProfile is a per-instance binding profile for a controller mod.
type ControllerProfile struct {
	Device    string            `json:"device,omitempty"`
	Bindings  map[string]string `json:"bindings"`
	UpdatedAt string            `json:"updatedAt,omitempty"`
}

// ControllerOptions lists supported actions and input tokens.
type ControllerOptions struct {
	Actions []string `json:"actions"`
	Inputs  []string `json:"inputs"`
}

// ControllerOptions returns the binding vocabulary for the editor.
func (s *LauncherService) ControllerOptions() ControllerOptions {
	return ControllerOptions{Actions: controller.Actions(), Inputs: controller.Inputs()}
}

// ControllerModStatus reports whether the instance can actually use a controller.
type ControllerModStatus struct {
	Loader        string   `json:"loader"`
	ControllerMod string   `json:"controllerMod,omitempty"`
	Mods          []string `json:"mods"`
	Ready         bool     `json:"ready"`
	ExportPath    string   `json:"exportPath,omitempty"`
}

// ListControllers returns connected controllers using macOS system_profiler.
func (s *LauncherService) ListControllers() ([]ControllerInfo, error) {
	devices, err := controller.List()
	if err != nil {
		return nil, err
	}
	out := make([]ControllerInfo, 0, len(devices))
	for _, d := range devices {
		out = append(out, ControllerInfo{Name: d.Name, Transport: d.Transport, Battery: d.Battery})
	}
	return out, nil
}

// InstanceControllerProfile returns the per-instance controller profile.
func (s *LauncherService) InstanceControllerProfile(instanceID string) (ControllerProfile, error) {
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return ControllerProfile{}, err
	}
	path := filepath.Join(s.instances.GameDir(inst.ID), "mc-launcher", "controller.json")
	profile, err := controller.Load(path)
	if err != nil {
		return ControllerProfile{}, err
	}
	if len(profile.Bindings) == 0 {
		profile = controller.Default("")
	}
	return ControllerProfile{Device: profile.Device, Bindings: profile.Bindings, UpdatedAt: profile.UpdatedAt}, nil
}

// SaveInstanceControllerProfile validates and stores the profile.
func (s *LauncherService) SaveInstanceControllerProfile(instanceID string, input ControllerProfile) (ControllerProfile, error) {
	if err := s.requireNotRunning(instanceID); err != nil {
		return ControllerProfile{}, err
	}
	if s.tasks != nil && s.tasks.HasActive(instanceID) {
		return ControllerProfile{}, fmt.Errorf("该实例有任务进行中，请先取消或等待完成")
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return ControllerProfile{}, err
	}
	profile := controller.Profile{Device: input.Device, Bindings: input.Bindings}
	if err := controller.Save(filepath.Join(s.instances.GameDir(inst.ID), "mc-launcher", "controller.json"), profile); err != nil {
		return ControllerProfile{}, err
	}
	return s.InstanceControllerProfile(inst.ID)
}

// ControllerModStatus detects Fabric/Forge and known controller mods.
func (s *LauncherService) ControllerModStatus(instanceID string) (ControllerModStatus, error) {
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return ControllerModStatus{}, err
	}
	status := ControllerModStatus{Loader: "vanilla"}
	home, _ := os.UserHomeDir()
	if version, err := meta.LoadVersionDir(filepath.Join(home, ".minecraft", "versions"), inst.VersionID); err == nil {
		for _, lib := range version.Libraries {
			name := strings.ToLower(lib.Name)
			if strings.Contains(name, "fabric-loader") {
				status.Loader = "fabric"
			} else if strings.Contains(name, "forge") && status.Loader == "vanilla" {
				status.Loader = "forge"
			}
		}
	}
	modsDir := filepath.Join(s.instances.GameDir(inst.ID), "mods")
	entries, _ := os.ReadDir(modsDir)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".jar") {
			continue
		}
		status.Mods = append(status.Mods, entry.Name())
		name := strings.ToLower(entry.Name())
		if strings.Contains(name, "midnightcontrols") {
			status.ControllerMod = "MidnightControls"
		} else if strings.Contains(name, "controllable") && status.ControllerMod == "" {
			status.ControllerMod = "Controllable"
		}
	}
	status.Ready = status.Loader == "fabric" && status.ControllerMod != ""
	status.ExportPath = filepath.Join(s.instances.GameDir(inst.ID), "mc-launcher", "controller.json")
	return status, nil
}

// ExportControllerProfile writes the neutral profile for a controller mod.
func (s *LauncherService) ExportControllerProfile(instanceID string) (string, error) {
	if err := s.requireNotRunning(instanceID); err != nil {
		return "", err
	}
	inst, err := s.instances.Load(instanceID)
	if err != nil {
		return "", err
	}
	profile, err := s.InstanceControllerProfile(inst.ID)
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.instances.GameDir(inst.ID), "mc-launcher", "controller-export.json")
	if err := controller.Save(path, controller.Profile{Device: profile.Device, Bindings: profile.Bindings}); err != nil {
		return "", err
	}
	return path, nil
}
