package wails

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"mc-launcher/internal/version"
)

const githubReleasesURL = "https://github.com/blackhilloldmonster/MC-Launcher/releases/latest"

// UpdateInfo describes the configured update sources for the Settings UI.
type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	Provider       string `json:"provider"`
	ManifestURL    string `json:"manifestUrl,omitempty"`
	DownloadURL    string `json:"downloadUrl"`
}

// UpdateInfo returns the active update source without contacting it.
func (s *LauncherService) UpdateInfo() UpdateInfo {
	base := updateBaseURL()
	info := UpdateInfo{
		CurrentVersion: version.Version,
		Provider:       "github",
		DownloadURL:    githubReleasesURL,
	}
	if base != "" {
		info.Provider = "endpoint+github"
		info.ManifestURL = strings.TrimRight(base, "/") + "/latest.json"
		info.DownloadURL = base
	}
	return info
}

// OpenUpdateDownload opens the configured manual download page.
func (s *LauncherService) OpenUpdateDownload() error {
	url := s.UpdateInfo().DownloadURL
	if url == "" {
		return fmt.Errorf("更新下载地址未配置")
	}
	return exec.Command("open", url).Start()
}

func updateBaseURL() string {
	if override := strings.TrimSpace(os.Getenv("MC_LAUNCHER_UPDATE_BASE")); override != "" {
		return override
	}
	return strings.TrimSpace(version.UpdateBaseURL)
}
