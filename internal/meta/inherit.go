package meta

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mc-launcher/internal/store"
)

// Merge overlays child on top of parent. Child scalars win; libraries and
// arguments are appended so that child entries can override parent entries
// during the later de-duplication pass.
func Merge(parent, child *VersionDetail) *VersionDetail {
	if parent == nil {
		return child
	}
	if child == nil {
		return parent
	}

	out := *child
	if out.ID == "" {
		out.ID = parent.ID
	}
	if out.Type == "" {
		out.Type = parent.Type
	}
	if out.MainClass == "" {
		out.MainClass = parent.MainClass
	}
	if out.Assets == "" {
		out.Assets = parent.Assets
	}
	if out.AssetIndex == nil {
		out.AssetIndex = parent.AssetIndex
	}
	if out.Downloads == nil {
		out.Downloads = parent.Downloads
	}
	if out.JavaVersion == nil {
		out.JavaVersion = parent.JavaVersion
	}
	if out.Logging == nil {
		out.Logging = parent.Logging
	}
	if out.MinecraftArguments == "" {
		out.MinecraftArguments = parent.MinecraftArguments
	}
	if out.MinimumLauncherVersion == 0 {
		out.MinimumLauncherVersion = parent.MinimumLauncherVersion
	}
	if out.ReleaseTime.IsZero() {
		out.ReleaseTime = parent.ReleaseTime
	}
	if out.Time.IsZero() {
		out.Time = parent.Time
	}

	// Child entries come first so that first-wins de-duplication gives the
	// child priority. Within one JSON file, earlier entries are the ones the
	// version author intended for the current platform (e.g. 1.16.5's
	// lwjgl 3.2.1 before the non-macOS 3.2.2 entry).
	out.Libraries = make([]Library, 0, len(parent.Libraries)+len(child.Libraries))
	out.Libraries = append(out.Libraries, child.Libraries...)
	out.Libraries = append(out.Libraries, parent.Libraries...)

	if parent.Arguments != nil || child.Arguments != nil {
		args := &Arguments{}
		if parent.Arguments != nil {
			args.Game = append(args.Game, parent.Arguments.Game...)
			args.JVM = append(args.JVM, parent.Arguments.JVM...)
		}
		if child.Arguments != nil {
			args.Game = append(args.Game, child.Arguments.Game...)
			args.JVM = append(args.JVM, child.Arguments.JVM...)
		}
		out.Arguments = args
	}

	out.InheritsFrom = ""
	return &out
}

// Resolve walks the inheritsFrom chain (child first) and merges it.
func Resolve(id string, fetch func(string) (*VersionDetail, error)) (*VersionDetail, error) {
	seen := map[string]bool{}
	var chain []*VersionDetail
	current := id
	for current != "" {
		if seen[current] {
			return nil, fmt.Errorf("inheritance cycle at %q", current)
		}
		seen[current] = true
		version, err := fetch(current)
		if err != nil {
			return nil, fmt.Errorf("resolve %q: %w", current, err)
		}
		if version == nil {
			return nil, fmt.Errorf("version %q not found", current)
		}
		chain = append(chain, version)
		current = version.InheritsFrom
	}
	if len(chain) == 0 {
		return nil, fmt.Errorf("version %q not found", id)
	}

	merged := chain[len(chain)-1]
	for i := len(chain) - 2; i >= 0; i-- {
		merged = Merge(merged, chain[i])
	}
	return merged, nil
}

// LoadVersionFile reads one version JSON file.
func LoadVersionFile(path string) (*VersionDetail, error) {
	var version VersionDetail
	if err := store.ReadJSON(path, &version); err != nil {
		return nil, err
	}
	return &version, nil
}

// LoadVersionDir resolves a version from a directory of version JSON files.
// Both <dir>/<id>.json and <dir>/<id>/<id>.json are accepted.
func LoadVersionDir(dir, id string) (*VersionDetail, error) {
	cache := map[string]*VersionDetail{}
	loading := map[string]bool{}

	var load func(string) (*VersionDetail, error)
	load = func(versionID string) (*VersionDetail, error) {
		if version, ok := cache[versionID]; ok {
			return version, nil
		}
		if loading[versionID] {
			return nil, fmt.Errorf("inheritance cycle at %q", versionID)
		}
		loading[versionID] = true
		defer delete(loading, versionID)

		path := filepath.Join(dir, versionID+".json")
		if _, err := os.Stat(path); err != nil {
			path = filepath.Join(dir, versionID, versionID+".json")
		}
		version, err := LoadVersionFile(path)
		if err != nil {
			return nil, fmt.Errorf("load %q: %w", versionID, err)
		}
		if version.InheritsFrom != "" {
			parent, err := load(version.InheritsFrom)
			if err != nil {
				return nil, fmt.Errorf("load parent of %q: %w", versionID, err)
			}
			version = Merge(parent, version)
		}
		cache[versionID] = version
		return version, nil
	}

	return load(id)
}

// FindSummary returns the manifest entry for id.
func FindSummary(manifest *Manifest, id string) (VersionSummary, bool) {
	if manifest == nil {
		return VersionSummary{}, false
	}
	for _, version := range manifest.Versions {
		if version.ID == id {
			return version, true
		}
	}
	return VersionSummary{}, false
}

// NormalizeType keeps only the two types exposed by the UI by default.
func NormalizeType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "release", "snapshot":
		return strings.ToLower(strings.TrimSpace(t))
	default:
		return strings.ToLower(strings.TrimSpace(t))
	}
}
