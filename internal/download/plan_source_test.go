package download

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"mc-launcher/internal/meta"
	"mc-launcher/internal/source"
)

func TestPlanVersionWithResolverMapsKnownResources(t *testing.T) {
	snap, err := source.NewSnapshot(source.Auto)
	if err != nil {
		t.Fatal(err)
	}
	env := meta.Environment{OS: "osx", Arch: "x86", OSVersion: "12.4", Features: map[string]bool{}}
	for _, versionID := range []string{"1.16.5", "1.21.11"} {
		t.Run(versionID, func(t *testing.T) {
			version, err := meta.LoadVersionDir("../../testdata/versions", versionID)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			files, err := PlanVersionWithResolver(version, env, Dirs{
				MinecraftDir: dir,
				LibrariesDir: filepath.Join(dir, "libraries"),
				AssetsDir:    filepath.Join(dir, "assets"),
				VersionsDir:  filepath.Join(dir, "versions"),
			}, snap)
			if err != nil {
				t.Fatal(err)
			}
			var client, library, logging, index bool
			for _, file := range files {
				switch {
				case strings.HasSuffix(file.Path, "/"+versionID+".jar"):
					client = true
					if !strings.HasPrefix(file.URL, source.ChinaBaseURL+"/v1/objects/") {
						t.Fatalf("client URL = %s", file.URL)
					}
					if len(file.FallbackURLs) != 1 || !strings.HasPrefix(file.FallbackURLs[0], "https://piston-data.mojang.com/") {
						t.Fatalf("client fallbacks = %v", file.FallbackURLs)
					}
				case strings.Contains(file.Path, "/libraries/"):
					library = true
					if !strings.HasPrefix(file.URL, source.ChinaBaseURL+"/maven/") {
						t.Fatalf("library URL = %s", file.URL)
					}
				case strings.Contains(file.Path, "/assets/log_configs/"):
					logging = true
					if !strings.HasPrefix(file.URL, "https://piston-data.mojang.com/") {
						t.Fatalf("logging should fall back to official, got %s", file.URL)
					}
				case strings.Contains(file.Path, "/assets/indexes/"):
					index = true
					if !strings.HasPrefix(file.URL, source.ChinaBaseURL+"/v1/packages/") {
						t.Fatalf("asset index URL = %s", file.URL)
					}
				}
			}
			if !client || !library || !logging || !index {
				t.Fatalf("missing resources: client=%v library=%v logging=%v index=%v", client, library, logging, index)
			}
		})
	}
}

func TestPlanAssetsWithResolverMapsAssets(t *testing.T) {
	snap, err := source.NewSnapshot(source.Auto)
	if err != nil {
		t.Fatal(err)
	}
	doc := &AssetIndexDoc{Objects: map[string]AssetObject{
		"minecraft/lang/zh_cn.json": {Hash: "aabbccddeeff00112233445566778899aabbccdd", Size: 42},
	}}
	files, err := PlanAssetsWithResolver(doc, t.TempDir(), snap)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("files = %d", len(files))
	}
	want := source.ChinaBaseURL + "/assets/aa/aabbccddeeff00112233445566778899aabbccdd"
	if files[0].URL != want {
		t.Fatalf("asset URL = %s, want %s", files[0].URL, want)
	}
	if len(files[0].FallbackURLs) != 1 || !strings.HasPrefix(files[0].FallbackURLs[0], "https://resources.download.minecraft.net/") {
		t.Fatalf("asset fallbacks = %v", files[0].FallbackURLs)
	}
}

func TestPlanVersionWithoutResolverKeepsOfficialURLs(t *testing.T) {
	version, err := meta.LoadVersionDir("../../testdata/versions", "1.21.11")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files, err := PlanVersion(version, meta.Environment{OS: "osx", Arch: "x86", Features: map[string]bool{}}, Dirs{
		MinecraftDir: dir,
		LibrariesDir: filepath.Join(dir, "libraries"),
		AssetsDir:    filepath.Join(dir, "assets"),
		VersionsDir:  filepath.Join(dir, "versions"),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.Contains(file.Path, "/libraries/") && strings.HasPrefix(file.URL, source.ChinaBaseURL) {
			t.Fatalf("PlanVersion unexpectedly rewrote %s", file.URL)
		}
	}
}

type testResolver struct {
	assetIndexURL string
}

func (r testResolver) Resolve(kind source.Kind, rawURL, versionID string) (string, bool) {
	if kind == source.KindAssetIndex && r.assetIndexURL != "" {
		return r.assetIndexURL, true
	}
	return rawURL, true
}

func TestFetchAssetIndexWithResolver(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"objects":{"minecraft/lang/zh_cn.json":{"hash":"aabbccddeeff00112233445566778899aabbccdd","size":42}}}`))
	}))
	defer srv.Close()

	idx := &meta.AssetIndex{ID: "29", URL: "https://piston-meta.mojang.com/v1/packages/x/29.json"}
	doc, err := FetchAssetIndexWithResolver(t.Context(), srv.Client(), idx, "", testResolver{assetIndexURL: srv.URL + "/index.json"})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Objects) != 1 {
		t.Fatalf("objects = %d", len(doc.Objects))
	}
}
