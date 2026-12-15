// Package appdir resolves the per-user application support directory.
package appdir

import (
	"os"
	"path/filepath"
)

const (
	// Name is the application name used for new installs.
	Name = "MC-Launcher"
	// LegacyName is the pre-v0.0.1 storage directory. It is kept as a
	// fallback so existing local instances and settings are not orphaned.
	LegacyName = "mcl-wails"
)

// SupportDir returns the application support directory. A new install uses
// MC-Launcher; if only the legacy directory exists, it is reused.
func SupportDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	base := filepath.Join(home, "Library", "Application Support")
	primary := filepath.Join(base, Name)
	if _, err := os.Stat(primary); err == nil {
		return primary, nil
	}
	legacy := filepath.Join(base, LegacyName)
	if _, err := os.Stat(legacy); err == nil {
		return legacy, nil
	}
	return primary, nil
}
