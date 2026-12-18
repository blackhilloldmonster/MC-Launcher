package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

func TestUpdateProvidersOrder(t *testing.T) {
	t.Setenv("MC_LAUNCHER_UPDATE_BASE", "https://cdn.example.com/mc-launcher")
	providers := updateProviders()
	if len(providers) != 2 {
		t.Fatalf("providers = %d, want 2", len(providers))
	}
	if providers[0].Name() != "endpoint" || providers[1].Name() != "github" {
		t.Fatalf("provider order = %s, %s", providers[0].Name(), providers[1].Name())
	}
}

func TestUpdateAssetMatcherPrefersZip(t *testing.T) {
	assets := []github.ReleaseAsset{
		{Name: "MC-Launcher-0.0.2-darwin-arm64.dmg"},
		{Name: "MC-Launcher-0.0.2-darwin-arm64.zip"},
	}
	req := updater.CheckRequest{Platform: "darwin", Arch: "arm64"}
	if got := updateAssetMatcher(req, assets); got != 1 {
		t.Fatalf("matcher = %d, want zip index 1", got)
	}
	assets = []github.ReleaseAsset{
		{Name: "MC-Launcher-0.0.2-darwin-amd64.zip"},
	}
	if got := updateAssetMatcher(updater.CheckRequest{Platform: "darwin", Arch: "arm64"}, assets); got != -1 {
		t.Fatalf("arch mismatch = %d, want -1", got)
	}
}
