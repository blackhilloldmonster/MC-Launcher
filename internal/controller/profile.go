package controller

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Profile is a per-instance controller mapping consumed by a controller mod.
type Profile struct {
	Device    string            `json:"device,omitempty"`
	Bindings  map[string]string `json:"bindings"`
	UpdatedAt string            `json:"updatedAt,omitempty"`
}

var actions = map[string]bool{
	"attack": true, "use": true, "jump": true, "sneak": true, "sprint": true,
	"forward": true, "back": true, "left": true, "right": true,
	"inventory": true, "drop": true, "pause": true, "pickItem": true,
	"hotbar1": true, "hotbar2": true, "hotbar3": true, "hotbar4": true,
	"hotbar5": true, "hotbar6": true, "hotbar7": true, "hotbar8": true, "hotbar9": true,
	"lookUp": true, "lookDown": true, "lookLeft": true, "lookRight": true,
}

var inputs = map[string]bool{
	"button.a": true, "button.b": true, "button.x": true, "button.y": true,
	"button.lb": true, "button.rb": true, "button.back": true, "button.start": true,
	"button.leftStick": true, "button.rightStick": true,
	"trigger.left": true, "trigger.right": true,
	"dpad.up": true, "dpad.down": true, "dpad.left": true, "dpad.right": true,
	"axis.leftX": true, "axis.leftY": true, "axis.rightX": true, "axis.rightY": true,
}

// Default returns a sensible Xbox-style mapping.
func Default(device string) Profile {
	return Profile{
		Device: device,
		Bindings: map[string]string{
			"attack": "trigger.right", "use": "trigger.left", "jump": "button.a",
			"sneak": "button.b", "sprint": "button.leftStick", "inventory": "button.y",
			"drop": "button.x", "pause": "button.start",
			"lookUp": "axis.rightY", "lookDown": "axis.rightY",
			"lookLeft": "axis.rightX", "lookRight": "axis.rightX",
			"forward": "axis.leftY", "back": "axis.leftY",
			"left": "axis.leftX", "right": "axis.leftX",
		},
	}
}

// Validate rejects unknown actions and input tokens.
func (p Profile) Validate() error {
	if len(p.Bindings) == 0 {
		return fmt.Errorf("controller profile has no bindings")
	}
	for action, input := range p.Bindings {
		if !actions[action] {
			return fmt.Errorf("unknown controller action %q", action)
		}
		if !inputs[input] {
			return fmt.Errorf("unknown controller input %q", input)
		}
	}
	return nil
}

// Load reads a profile; a missing file returns an empty profile.
func Load(path string) (Profile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Profile{Bindings: map[string]string{}}, nil
		}
		return Profile{}, err
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		return Profile{}, err
	}
	if p.Bindings == nil {
		p.Bindings = map[string]string{}
	}
	return p, nil
}

// Save validates and writes the profile atomically.
func Save(path string, p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	p.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Actions returns the supported action names in stable order.
func Actions() []string {
	out := make([]string, 0, len(actions))
	for action := range actions {
		out = append(out, action)
	}
	sort.Strings(out)
	return out
}

// Inputs returns the supported input tokens in stable order.
func Inputs() []string {
	out := make([]string, 0, len(inputs))
	for input := range inputs {
		out = append(out, input)
	}
	sort.Strings(out)
	return out
}
