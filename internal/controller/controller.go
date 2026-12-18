// Package controller detects macOS game controllers and stores per-instance
// binding profiles. It does not inject input into Minecraft.
package controller

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

type Device struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Battery   string `json:"battery,omitempty"`
}

// List asks macOS for connected USB and Bluetooth devices.
func List() ([]Device, error) {
	out, err := exec.Command("system_profiler", "-json", "SPUSBDataType", "SPBluetoothDataType").Output()
	if err != nil {
		return nil, err
	}
	return Parse(out)
}

// Parse extracts controller-like devices from system_profiler JSON.
func Parse(data []byte) ([]Device, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("system_profiler JSON: %w", err)
	}
	seen := map[string]bool{}
	var devices []Device
	var walk func(any, string)
	walk = func(value any, transport string) {
		switch v := value.(type) {
		case map[string]any:
			name := stringValue(v["_name"])
			if name == "" {
				name = stringValue(v["name"])
			}
			if name != "" && looksLikeController(name) && !seen[name] {
				seen[name] = true
				devices = append(devices, Device{Name: name, Transport: transport, Battery: findBattery(v)})
			}
			for key, child := range v {
				next := transport
				if key == "SPUSBDataType" {
					next = "USB"
				} else if key == "SPBluetoothDataType" {
					next = "Bluetooth"
				}
				walk(child, next)
			}
		case []any:
			for _, child := range v {
				walk(child, transport)
			}
		}
	}
	walk(root, "")
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })
	return devices, nil
}

func looksLikeController(name string) bool {
	n := strings.ToLower(name)
	for _, keyword := range []string{"xbox", "dualsense", "dualshock", "playstation", "joy-con", "joycon", "switch pro", "gamepad", "8bitdo", "hori", "steam controller", "backbone"} {
		if strings.Contains(n, keyword) {
			return true
		}
	}
	return false
}

func stringValue(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func findBattery(value any) string {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if strings.Contains(strings.ToLower(key), "battery") {
				if s := stringValue(child); s != "" {
					return s
				}
			}
			if result := findBattery(child); result != "" {
				return result
			}
		}
	case []any:
		for _, child := range v {
			if result := findBattery(child); result != "" {
				return result
			}
		}
	}
	return ""
}
