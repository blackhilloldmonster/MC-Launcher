package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mc-launcher/internal/download"
	sourcepkg "mc-launcher/internal/source"
)

// Source is one manually selectable JRE download.
type Source struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Version    string   `json:"version"`
	Major      int      `json:"major"`
	Component  string   `json:"component"`
	Platform   string   `json:"platform"`
	URL        string   `json:"url"`
	MirrorURLs []string `json:"mirrorUrls,omitempty"`
	Size       int64    `json:"size"`
	SHA256     string   `json:"sha256"`
	Note       string   `json:"note"`
}

// Sources returns the built-in Adoptium/Temurin JRE catalog for Intel macOS.
// These are direct, no-install archives; the user selects one explicitly.
func Sources() []Source {
	return []Source{
		{
			ID: "temurin-8-x64", Label: "Temurin 8 (Intel x64)", Version: "8u514b01",
			Major: 8, Component: "jre-legacy", Platform: "macos-x86_64",
			URL: "https://github.com/adoptium/temurin8-binaries/releases/download/jdk8u514-b01/OpenJDK8U-jre_x64_mac_hotspot_8u514b01.tar.gz",
			MirrorURLs: []string{
				"https://mirror.tuna.tsinghua.edu.cn/Adoptium/8/jre/x64/mac/OpenJDK8U-jre_x64_mac_hotspot_8u514b01.tar.gz",
				"https://mirrors.ustc.edu.cn/adoptium/releases/temurin8-binaries/LatestRelease/OpenJDK8U-jre_x64_mac_hotspot_8u514b01.tar.gz",
			},
			SHA256: "5690d86985a82616ce20befdf9d8d920460acca63e2eeacd37b5fff0b8b2c734",
			Note:   "1.16.5 及更早；Java 8 无 arm64 版",
		},
		{
			ID: "temurin-17-x64", Label: "Temurin 17 (Intel x64)", Version: "17.0.21.1+2",
			Major: 17, Component: "java-runtime-gamma", Platform: "macos-x86_64",
			URL: "https://github.com/adoptium/temurin17-binaries/releases/download/jdk-17.0.21.1%2B2/OpenJDK17U-jre_x64_mac_hotspot_17.0.21.1_2.tar.gz",
			MirrorURLs: []string{
				"https://mirror.tuna.tsinghua.edu.cn/Adoptium/17/jre/x64/mac/OpenJDK17U-jre_x64_mac_hotspot_17.0.21.1_2.tar.gz",
			},
			SHA256: "5b92ba9954ca63470e896cb50acd17c94dc95d03208803617d04dc53ea2c845b",
			Note:   "1.18–1.20.4",
		},
		{
			ID: "temurin-21-x64", Label: "Temurin 21 (Intel x64)", Version: "21.0.13.1+2",
			Major: 21, Component: "java-runtime-delta", Platform: "macos-x86_64",
			URL: "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.13.1%2B2/OpenJDK21U-jre_x64_mac_hotspot_21.0.13.1_2.tar.gz",
			MirrorURLs: []string{
				"https://mirror.tuna.tsinghua.edu.cn/Adoptium/21/jre/x64/mac/OpenJDK21U-jre_x64_mac_hotspot_21.0.13.1_2.tar.gz",
			},
			SHA256: "10cee6ba4cd83fd4613a3f0bb3ef9dddd68c68d5f3ccfcc7e456707c9e1eafe0",
			Note:   "1.20.5 及以后（含 1.21.x）",
		},
		{
			ID: "temurin-25-x64", Label: "Temurin 25 (Intel x64)", Version: "25.0.5.1+2",
			Major: 25, Component: "java-runtime-epsilon", Platform: "macos-x86_64",
			URL: "https://github.com/adoptium/temurin25-binaries/releases/download/jdk-25.0.5.1%2B2/OpenJDK25U-jre_x64_mac_hotspot_25.0.5.1_2.tar.gz",
			MirrorURLs: []string{
				"https://mirror.tuna.tsinghua.edu.cn/Adoptium/25/jre/x64/mac/OpenJDK25U-jre_x64_mac_hotspot_25.0.5.1_2.tar.gz",
				"https://mirrors.ustc.edu.cn/adoptium/releases/temurin25-binaries/LatestRelease/OpenJDK25U-jre_x64_mac_hotspot_25.0.5.1_2.tar.gz",
			},
			SHA256: "fac7e81bba96b45cfc3381dbc8bbca6ffd129e3e30aed70493245b61dde7d639",
			Note:   "最新快照；macOS 12 未认证",
		},
		{
			ID: "temurin-17-arm64", Label: "Temurin 17 (Apple Silicon aarch64)", Version: "17.0.21.1+2",
			Major: 17, Component: "java-runtime-gamma", Platform: "macos-arm64",
			URL: "https://github.com/adoptium/temurin17-binaries/releases/download/jdk-17.0.21.1%2B2/OpenJDK17U-jre_aarch64_mac_hotspot_17.0.21.1_2.tar.gz",
			MirrorURLs: []string{
				"https://mirror.tuna.tsinghua.edu.cn/Adoptium/17/jre/aarch64/mac/OpenJDK17U-jre_aarch64_mac_hotspot_17.0.21.1_2.tar.gz",
			},
			SHA256: "398046289ca1acef2d3800d74c55a31f08b2fee32a17ee7c1c4e4ad7489f8311",
			Note:   "Apple Silicon；1.18–1.20.4",
		},
		{
			ID: "temurin-21-arm64", Label: "Temurin 21 (Apple Silicon aarch64)", Version: "21.0.13.1+2",
			Major: 21, Component: "java-runtime-delta", Platform: "macos-arm64",
			URL: "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.13.1%2B2/OpenJDK21U-jre_aarch64_mac_hotspot_21.0.13.1_2.tar.gz",
			MirrorURLs: []string{
				"https://mirror.tuna.tsinghua.edu.cn/Adoptium/21/jre/aarch64/mac/OpenJDK21U-jre_aarch64_mac_hotspot_21.0.13.1_2.tar.gz",
			},
			SHA256: "848feb1906c7de79de4f8391636042193fbd46eff86e26299506c4656f62c260",
			Note:   "Apple Silicon；1.20.5 及以后",
		},
		{
			ID: "temurin-25-arm64", Label: "Temurin 25 (Apple Silicon aarch64)", Version: "25.0.5.1+2",
			Major: 25, Component: "java-runtime-epsilon", Platform: "macos-arm64",
			URL: "https://github.com/adoptium/temurin25-binaries/releases/download/jdk-25.0.5.1%2B2/OpenJDK25U-jre_aarch64_mac_hotspot_25.0.5.1_2.tar.gz",
			MirrorURLs: []string{
				"https://mirror.tuna.tsinghua.edu.cn/Adoptium/25/jre/aarch64/mac/OpenJDK25U-jre_aarch64_mac_hotspot_25.0.5.1_2.tar.gz",
				"https://mirrors.ustc.edu.cn/adoptium/releases/temurin25-binaries/LatestRelease/OpenJDK25U-jre_aarch64_mac_hotspot_25.0.5.1_2.tar.gz",
			},
			SHA256: "70adbb3ce5cf924c8b60dd84272fdd5fba6d021014aa0c1f5cf66a198bd270c5",
			Note:   "Apple Silicon；最新快照，macOS 12 未认证",
		},
	}
}

// FindFor returns the catalog entry for a component/platform/major. Java 8 has
// no arm64 catalog entry, so callers still need to handle "not found".
func FindFor(component, platform string, major int) (Source, bool) {
	for _, src := range Sources() {
		if src.Component != component || src.Platform != platform {
			continue
		}
		if major != 0 && src.Major != major {
			continue
		}
		return src, true
	}
	return Source{}, false
}

// FindSource returns one catalog entry by id.
func FindSource(id string) (Source, bool) {
	for _, source := range Sources() {
		if source.ID == id {
			return source, true
		}
	}
	return Source{}, false
}

// InstallSource downloads and installs a direct Temurin archive into the
// managed layout expected by Resolve (jre.bundle/Contents/Home). It keeps the
// official URL only for compatibility; use InstallSourceWithSnapshot for
// source-aware fallback.
func InstallSource(ctx context.Context, source Source, root string, dl *download.Downloader) (string, error) {
	return installSource(ctx, source, root, dl, []string{source.URL})
}

// InstallSourceWithSnapshot selects mirror/official URLs from a task snapshot
// and installs the archive. The archive layout and SHA-256 checks are unchanged.
func InstallSourceWithSnapshot(ctx context.Context, source Source, root string, dl *download.Downloader, snap sourcepkg.Snapshot) (string, error) {
	return installSource(ctx, source, root, dl, sourceURLs(source, snap))
}

func sourceURLs(source Source, snap sourcepkg.Snapshot) []string {
	urls := make([]string, 0, 1+len(source.MirrorURLs))
	switch snap.ID {
	case sourcepkg.Official:
		urls = append(urls, source.URL)
	case sourcepkg.China:
		urls = append(urls, source.MirrorURLs...)
		if len(urls) == 0 {
			urls = append(urls, source.URL)
		}
	default:
		urls = append(urls, source.MirrorURLs...)
		urls = append(urls, source.URL)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

func installSource(ctx context.Context, source Source, root string, dl *download.Downloader, urls []string) (string, error) {
	if source.URL == "" || source.SHA256 == "" || source.Component == "" {
		return "", fmt.Errorf("runtime source is incomplete")
	}
	if root == "" {
		return "", fmt.Errorf("runtime root is empty")
	}
	platform := source.Platform
	if platform == "" {
		platform = "macos-x86_64"
	}
	if dl == nil {
		dl = download.New(nil)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(root, ".source-install-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(work) }()
	archive := filepath.Join(work, "runtime.tar.gz")
	if len(urls) == 0 {
		return "", fmt.Errorf("runtime source has no download URL")
	}
	if err := dl.Download(ctx, []download.File{{
		URL: urls[0], FallbackURLs: urls[1:], Path: archive, SHA256: source.SHA256, Size: source.Size,
	}}); err != nil {
		return "", fmt.Errorf("download runtime: %w", err)
	}
	payload := filepath.Join(work, "payload")
	if err := os.MkdirAll(payload, 0o755); err != nil {
		return "", err
	}
	if _, _, err := extractTarGz(archive, payload); err != nil {
		return "", err
	}
	home, err := findJavaHome(payload)
	if err != nil {
		return "", err
	}
	stage := filepath.Join(work, "stage")
	bundleHome := filepath.Join(stage, "jre.bundle", "Contents", "Home")
	if err := os.MkdirAll(filepath.Dir(bundleHome), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(home, bundleHome); err != nil {
		return "", err
	}
	if !IsExecutable(filepath.Join(bundleHome, "bin", "java")) {
		return "", fmt.Errorf("installed JRE has no executable bin/java")
	}
	if _, err := os.Stat(filepath.Join(bundleHome, "legal")); err != nil {
		return "", fmt.Errorf("installed JRE has no legal directory")
	}
	target := filepath.Join(root, source.Component, platform)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(target); err == nil {
		if err := os.RemoveAll(target); err != nil {
			return "", err
		}
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	return target, nil
}

func findJavaHome(root string) (string, error) {
	var found string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		if filepath.Base(path) == "Home" && filepath.Base(filepath.Dir(path)) == "Contents" {
			if IsExecutable(filepath.Join(path, "bin", "java")) {
				found = path
				return filepath.SkipAll
			}
		}
		return nil
	})
	if err != nil && err != filepath.SkipAll {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("archive does not contain Contents/Home/bin/java")
	}
	return found, nil
}

// RemoveRuntime deletes one managed runtime component.
func RemoveRuntime(root, component, platform string) error {
	if component == "" {
		return fmt.Errorf("runtime component is empty")
	}
	if platform == "" {
		platform = "macos-x86_64"
	}
	target := filepath.Join(root, component, platform)
	if !strings.HasPrefix(filepath.Clean(target), filepath.Clean(root)+string(filepath.Separator)) {
		return fmt.Errorf("runtime path escapes root")
	}
	return os.RemoveAll(target)
}
