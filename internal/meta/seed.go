package meta

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Seed metadata is embedded at build time. It contains only metadata, never
// client jars, libraries, or asset objects.
//
//go:embed seed/*.json
var seedFS embed.FS

var seedVersionIDs = []string{"1.21.11", "1.20.4", "1.16.5", "1.12.2"}

// SeedVersionIDs returns the versions covered by the embedded metadata.
func SeedVersionIDs() []string {
	return append([]string(nil), seedVersionIDs...)
}

// SeedManifestBytes returns the original embedded manifest JSON.
func SeedManifestBytes() ([]byte, error) {
	return seedFS.ReadFile("seed/manifest.json")
}

// SeedManifest returns the embedded version manifest.
func SeedManifest() (*Manifest, error) {
	data, err := SeedManifestBytes()
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("seed manifest: %w", err)
	}
	if len(manifest.Versions) == 0 {
		return nil, fmt.Errorf("seed manifest contains no versions")
	}
	return &manifest, nil
}

// SeedVersionBytes returns the original embedded version JSON.
func SeedVersionBytes(id string) ([]byte, error) {
	return seedFS.ReadFile(filepath.ToSlash(filepath.Join("seed", id+".json")))
}

// SeedVersion returns one embedded version JSON.
func SeedVersion(id string) (*VersionDetail, error) {
	data, err := SeedVersionBytes(id)
	if err != nil {
		return nil, err
	}
	var version VersionDetail
	if err := json.Unmarshal(data, &version); err != nil {
		return nil, fmt.Errorf("seed version %s: %w", id, err)
	}
	if version.ID == "" || version.MainClass == "" {
		return nil, fmt.Errorf("seed version %s is incomplete", id)
	}
	return &version, nil
}

// SeedAssetIndexBytes returns the embedded assets index for an index ID.
func SeedAssetIndexBytes(indexID string) ([]byte, error) {
	return seedFS.ReadFile(filepath.ToSlash(filepath.Join("seed", "assets-"+indexID+".json")))
}

// SeedAssetIndexID returns the assets index ID declared by a seeded version.
func SeedAssetIndexID(versionID string) (string, error) {
	version, err := SeedVersion(versionID)
	if err != nil {
		return "", err
	}
	if version.AssetIndex == nil || version.AssetIndex.ID == "" {
		return "", fmt.Errorf("seed version %s has no assets index", versionID)
	}
	return version.AssetIndex.ID, nil
}

// WriteSeedMetadata writes missing or invalid metadata into the launcher cache
// and the shared Minecraft directory. Existing valid files are left untouched.
func WriteSeedMetadata(appDir, minecraftDir string) error {
	return writeSeedMetadata(appDir, minecraftDir, false)
}

// RefreshSeedMetadata overwrites valid metadata with the embedded copy. It is
// used by the explicit Settings action, not by normal startup.
func RefreshSeedMetadata(appDir, minecraftDir string) error {
	return writeSeedMetadata(appDir, minecraftDir, true)
}

func writeSeedMetadata(appDir, minecraftDir string, force bool) error {
	manifestBytes, err := SeedManifestBytes()
	if err != nil {
		return err
	}
	if err := writeSeedFile(filepath.Join(appDir, "cache", "version_manifest_v2.json"), manifestBytes, force, func(data []byte) bool {
		var m Manifest
		return json.Unmarshal(data, &m) == nil && len(m.Versions) > 0
	}); err != nil {
		return err
	}
	for _, versionID := range seedVersionIDs {
		data, err := SeedVersionBytes(versionID)
		if err != nil {
			return err
		}
		var version VersionDetail
		if err := json.Unmarshal(data, &version); err != nil {
			return fmt.Errorf("seed version %s: %w", versionID, err)
		}
		if version.ID != versionID || version.MainClass == "" {
			return fmt.Errorf("seed version %s is incomplete", versionID)
		}
		versionPath := filepath.Join(minecraftDir, "versions", versionID, versionID+".json")
		if err := writeSeedFile(versionPath, data, force, func(raw []byte) bool {
			var v VersionDetail
			return json.Unmarshal(raw, &v) == nil && v.ID == versionID && v.MainClass != ""
		}); err != nil {
			return err
		}
		if version.AssetIndex == nil || version.AssetIndex.ID == "" {
			continue
		}
		indexBytes, err := SeedAssetIndexBytes(version.AssetIndex.ID)
		if err != nil {
			return err
		}
		indexPath := filepath.Join(minecraftDir, "assets", "indexes", version.AssetIndex.ID+".json")
		if err := writeSeedFile(indexPath, indexBytes, force, func(raw []byte) bool {
			var doc struct {
				Objects map[string]json.RawMessage `json:"objects"`
			}
			return json.Unmarshal(raw, &doc) == nil && len(doc.Objects) > 0
		}); err != nil {
			return err
		}
	}
	return nil
}

func writeSeedFile(path string, data []byte, force bool, valid func([]byte) bool) error {
	if !force {
		if existing, err := os.ReadFile(path); err == nil && valid(existing) {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".seed"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
