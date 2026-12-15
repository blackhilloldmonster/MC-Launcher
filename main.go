package main

import (
	"context"
	"embed"
	"log"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/updater"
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

	gh, err := github.New(github.Config{
		Repository:    "blackhilloldmonster/MC-Launcher",
		ChecksumAsset: "SHA256SUMS",
	})
	if err != nil {
		log.Printf("updater provider: %v", err)
	} else if err := app.Updater.Init(updater.Config{
		CurrentVersion: version.Version,
		Providers:      []updater.Provider{gh},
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

	// Closing the main window keeps the app alive in the menu bar.
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})

	tray := buildTray(app, window, launcher.GetSettings().TrayIconStyle)
	app.Event.On("settings:tray", func(e *application.CustomEvent) {
		style, _ := e.Data.(string)
		tray = replaceTray(app, tray, window, style)
	})

	// Clicking the Dock icon after hiding the window should also restore it.
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(_ *application.ApplicationEvent) {
		showMainWindow(window)
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func buildTray(app *application.App, window application.Window, style string) *application.SystemTray {
	tray := app.SystemTray.New()
	tray.SetTooltip("MC-Launcher · Minecraft 离线启动器")
	if style == "mono" {
		tray.SetTemplateIcon(trayMonoIcon)
	} else {
		tray.SetIcon(trayColorIcon)
	}

	menu := app.NewMenu()
	menu.Add("显示 MC-Launcher").OnClick(func(_ *application.Context) {
		showMainWindow(window)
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
		showMainWindow(window)
	})
	return tray
}

func replaceTray(app *application.App, old *application.SystemTray, window application.Window, style string) *application.SystemTray {
	next := buildTray(app, window, style)
	if old != nil {
		old.Destroy()
	}
	return next
}

func showMainWindow(window application.Window) {
	window.UnMinimise()
	window.Show()
	window.Focus()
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
