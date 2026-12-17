package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestSeedMetadataIsComplete(t *testing.T) {
	ids := SeedVersionIDs()
	if len(ids) != 4 {
		t.Fatalf("versions = %v", ids)
	}
	manifest, err := SeedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, ok := FindSummary(manifest, id); !ok {
			t.Fatalf("manifest missing %s", id)
		}
		version, err := SeedVersion(id)
		if err != nil {
			t.Fatal(err)
		}
		if version.AssetIndex == nil {
			t.Fatalf("%s has no assets index", id)
		}
		data, err := SeedAssetIndexBytes(version.AssetIndex.ID)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Objects map[string]json.RawMessage `json:"objects"`
		}
		if err := json.Unmarshal(data, &doc); err != nil || len(doc.Objects) == 0 {
			t.Fatalf("%s index invalid: %v", id, err)
		}
	}
}

func TestWriteSeedMetadataSupportsOfflineCaches(t *testing.T) {
	appDir, minecraftDir := t.TempDir(), t.TempDir()
	if err := WriteSeedMetadata(appDir, minecraftDir); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(appDir, "cache", "version_manifest_v2.json")
	manifest, err := FetchManifestFrom(context.Background(), http.DefaultClient, "http://127.0.0.1:1/manifest.json", manifestPath, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Versions) == 0 {
		t.Fatal("empty manifest")
	}
	for _, id := range SeedVersionIDs() {
		cache := filepath.Join(minecraftDir, "versions", id, id+".json")
		if _, err := FetchVersion(context.Background(), http.DefaultClient, "http://127.0.0.1:1/"+id+".json", cache); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	if err := WriteSeedMetadata(appDir, minecraftDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(minecraftDir, "assets", "indexes", "1.16.json")); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshSeedMetadataOverwritesInvalidCache(t *testing.T) {
	appDir, minecraftDir := t.TempDir(), t.TempDir()
	path := filepath.Join(minecraftDir, "versions", "1.16.5", "1.16.5.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RefreshSeedMetadata(appDir, minecraftDir); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadVersionFile(path); err != nil {
		t.Fatal(err)
	}
}
