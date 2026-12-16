// Package appdir resolves the per-user application support directory.
package appdir

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	// Name is the application name used for new installs.
	Name = "MC-Launcher"
	// LegacyName is the pre-v0.0.1 storage directory. It is migrated to Name
	// on first launch so existing instances and settings are not orphaned.
	LegacyName = "mcl-wails"
)

// SupportDir returns the application support directory. A new install uses
// MC-Launcher. If only the legacy directory exists, it is renamed to the new
// location once so instances, runtimes, cache, and settings move together.
func SupportDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return EnsureDir(filepath.Join(home, "Library", "Application Support"))
}

// EnsureDir resolves the application directory under base. It is exported for
// tests; callers normally use SupportDir.
func EnsureDir(base string) (string, error) {
	primary := filepath.Join(base, Name)
	if _, err := os.Stat(primary); err == nil {
		return primary, nil
	}
	legacy := filepath.Join(base, LegacyName)
	if _, err := os.Stat(legacy); err == nil {
		if err := os.Rename(legacy, primary); err != nil {
			return "", fmt.Errorf("migrate legacy app data %s -> %s: %w", legacy, primary, err)
		}
	}
	return primary, nil
}
