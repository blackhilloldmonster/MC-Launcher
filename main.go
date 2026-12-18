package main

import (
	"context"
	"embed"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/endpoint"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"

	"mc-launcher/internal/instance"
	"mc-launcher/internal/version"
	uiappwails "mc-launcher/uiapp/wails"
)

// The frontend build output is embedded into the binary. Keep main.go at the
// module root so the embed path stays stable; the service layer will live in
// uiapp/wails and the business kernel in internal/.
//
//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/tray/color.png
var trayColorIcon []byte

//go:embed build/tray/mono.png
var trayMonoIcon []byte

var updaterReady bool

func main() {
	instanceStore, err := instance.NewStore("", "")
	if err != nil {
		log.Fatal(err)
	}

	launcher := uiappwails.NewLauncherService(instanceStore)
	dockService := dock.New()
	app := application.New(application.Options{
		Name:        "MC-Launcher",
		Description: "Minecraft 离线单机启动器",
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Services: []application.Service{
			application.NewService(launcher),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	providers := updateProviders()
	if len(providers) == 0 {
		log.Printf("updater provider: no usable update source")
	} else if err := app.Updater.Init(updater.Config{
		CurrentVersion: version.Version,
		Providers:      providers,
		CheckInterval:  12 * time.Hour,
	}); err != nil {
		log.Printf("updater init: %v", err)
	} else {
		updaterReady = true
	}

	menu := app.Menu.New()
	app.Menu.SetApplicationMenu(menu)
	appMenu := menu.AddSubmenu("MC-Launcher")
	appMenu.Add("检查更新…").OnClick(func(_ *application.Context) {
		checkForUpdates(app)
	})
	appMenu.AddSeparator()
	appMenu.Add("退出 MC-Launcher").OnClick(func(_ *application.Context) {
		app.Quit()
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "MC-Launcher",
		Width:            1280,
		Height:           780,
		BackgroundColour: application.NewRGB(17, 21, 18),
		URL:              "/",
		Mac: application.MacWindow{
			// Keep the native traffic lights in their standard position and
			// restrict window dragging to the HTML titlebar.
			TitleBar: application.MacTitleBarHidden,
		},
	})

	// Closing the main window keeps the app alive in the menu bar and removes
	// its Dock icon. If the window is fullscreen or zoomed, restore it first so
	// the user sees the normal-size window before it disappears into the tray.
	var closePending atomic.Bool
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		if closePending.Swap(true) {
			return
		}
		go func() {
			defer closePending.Store(false)
			hideMainWindow(window, dockService)
		}()
	})

	tray := buildTray(app, window, dockService, launcher.GetSettings().TrayIconStyle)
	app.Event.On("settings:tray", func(e *application.CustomEvent) {
		style, _ := e.Data.(string)
		tray = replaceTray(app, tray, window, dockService, style)
	})

	// Clicking the Dock icon after hiding the window should also restore it.
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(_ *application.ApplicationEvent) {
		showMainWindow(window, dockService)
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func updateProviders() []updater.Provider {
	base := strings.TrimSpace(version.UpdateBaseURL)
	if override := strings.TrimSpace(os.Getenv("MC_LAUNCHER_UPDATE_BASE")); override != "" {
		base = override
	}
	var providers []updater.Provider
	if base != "" {
		manifestURL := strings.TrimRight(base, "/") + "/latest.json"
		if provider, err := endpoint.New(endpoint.Config{URL: manifestURL, Channel: "stable"}); err != nil {
			log.Printf("update endpoint %s: %v", manifestURL, err)
		} else {
			providers = append(providers, provider)
		}
	}
	gh, err := github.New(github.Config{
		Repository:    "blackhilloldmonster/MC-Launcher",
		ChecksumAsset: "SHA256SUMS",
		AssetMatcher:  updateAssetMatcher,
	})
	if err != nil {
		log.Printf("github updater provider: %v", err)
	} else {
		providers = append(providers, gh)
	}
	return providers
}

// updateAssetMatcher prefers installable archives over DMG files. The Wails
// updater only extracts .zip/.tar.gz; a .dmg would be passed to the helper as
// a plain file and cannot replace an .app bundle.
func updateAssetMatcher(req updater.CheckRequest, assets []github.ReleaseAsset) int {
	platform := strings.ToLower(req.Platform)
	arch := strings.ToLower(req.Arch)
	for i, asset := range assets {
		name := strings.ToLower(asset.Name)
		if !strings.HasSuffix(name, ".zip") && !strings.HasSuffix(name, ".tar.gz") {
			continue
		}
		if platform != "" && !strings.Contains(name, platform) {
			continue
		}
		if arch != "" {
			switch arch {
			case "amd64":
				if !strings.Contains(name, "amd64") && !strings.Contains(name, "x86_64") && !strings.Contains(name, "x64") {
					continue
				}
			case "arm64":
				if !strings.Contains(name, "arm64") && !strings.Contains(name, "aarch64") {
					continue
				}
			default:
				if !strings.Contains(name, arch) {
					continue
				}
			}
		}
		return i
	}
	return -1
}

func buildTray(app *application.App, window application.Window, dockService *dock.DockService, style string) *application.SystemTray {
	tray := app.SystemTray.New()
	tray.SetTooltip("MC-Launcher · Minecraft 离线启动器")
	if style == "mono" {
		tray.SetTemplateIcon(trayMonoIcon)
	} else {
		tray.SetIcon(trayColorIcon)
	}

	menu := app.NewMenu()
	menu.Add("显示 MC-Launcher").OnClick(func(_ *application.Context) {
		showMainWindow(window, dockService)
	})
	menu.Add("检查更新…").OnClick(func(_ *application.Context) {
		checkForUpdates(app)
	})
	menu.AddSeparator()
	menu.Add("退出 MC-Launcher").OnClick(func(_ *application.Context) {
		app.Quit()
	})
	tray.SetMenu(menu)
	tray.OnClick(func() {
		showMainWindow(window, dockService)
	})
	return tray
}

func replaceTray(app *application.App, old *application.SystemTray, window application.Window, dockService *dock.DockService, style string) *application.SystemTray {
	next := buildTray(app, window, dockService, style)
	if old != nil {
		old.Destroy()
	}
	return next
}

// showMainWindow restores the Dock icon before bringing the window back. The
// dock service dispatches to the AppKit main thread synchronously, so it must
// not be called directly from a tray/menu callback that is already on it.
func showMainWindow(window application.Window, dockService *dock.DockService) {
	go func() {
		dockService.ShowAppIcon()
		window.UnMinimise()
		window.Show()
		window.Focus()
	}()
}

// hideMainWindow restores a fullscreen or zoomed window to its normal size
// first, giving the resize animation time to finish before hiding the window
// and removing the Dock icon. The close hook runs on a background goroutine.
func hideMainWindow(window application.Window, dockService *dock.DockService) {
	if window.IsFullscreen() {
		window.UnFullscreen()
		time.Sleep(700 * time.Millisecond)
	} else if window.IsMaximised() {
		window.UnMaximise()
		time.Sleep(350 * time.Millisecond)
	}
	window.Hide()
	dockService.HideAppIcon()
}

func checkForUpdates(app *application.App) {
	if !updaterReady {
		app.Dialog.Error().SetTitle("更新不可用").SetMessage("更新源初始化失败，请查看日志。").Show()
		return
	}
	go func() {
		if err := app.Updater.CheckAndInstall(context.Background()); err != nil {
			app.Logger.Error("updater check", "error", err)
			app.Dialog.Error().SetTitle("检查更新失败").SetMessage(err.Error()).Show()
		}
	}()
}
