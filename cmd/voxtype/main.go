package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"voxtype/internal/app"
	"voxtype/internal/appdata"
	"voxtype/internal/audio"
	"voxtype/internal/hotkey"
)

const (
	appName            = "Taypza"
	appTagline         = "Speak. Type. Done."
	appDescription     = "Fast, private, offline speech-to-text."
	linuxApplicationID = "com.taypza.Taypza"
)

//go:embed all:assets
var assets embed.FS

func main() {
	webviewDataDir := prepareDataDir()
	service := app.NewService()
	a := application.New(application.Options{
		Name:        appName,
		Description: appDescription,
		Icon:        appIcon(),
		Services:    []application.Service{application.NewService(service)},
		Assets:      application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Linux: application.LinuxOptions{
			ApplicationID: linuxApplicationID,
			ProgramName:   linuxApplicationID,
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: webviewDataDir,
		},
	})
	window := a.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:        "main",
		Title:       appName,
		Width:       360,
		Height:      190,
		MinWidth:    336,
		MinHeight:   166,
		URL:         "/",
		Hidden:      true,
		AlwaysOnTop: true,
		Windows: application.WindowsWindow{
			// Use the supported WS_EX_TOOLWINDOW behavior instead of changing
			// extended styles after WebView2 has been created.
			HiddenOnTaskbar: true,
		},
	})

	// A hidden Wails window still loads its frontend. Never reveal it before
	// WebView2 has completed initialization: showing it too early can expose a
	// blank native surface. Global shortcuts may arrive first, so remember a
	// pending show and perform it as soon as the runtime is ready.
	var windowReady atomic.Bool
	var pendingShow atomic.Bool
	var windowMu sync.Mutex

	showWhenReady := func() {
		windowMu.Lock()
		defer windowMu.Unlock()
		if !windowReady.Load() {
			pendingShow.Store(true)
			return
		}
		pendingShow.Store(false)
		if service.Status().State == audio.Recording {
			showFloatingWindow(window)
		}
	}
	hideWidget := func() {
		windowMu.Lock()
		defer windowMu.Unlock()
		pendingShow.Store(false)
		window.Hide()
	}
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(_ *application.WindowEvent) {
		windowMu.Lock()
		defer windowMu.Unlock()
		windowReady.Store(true)
		if pendingShow.Swap(false) && service.Status().State == audio.Recording {
			showFloatingWindow(window)
		}
	})

	shortcuts := hotkey.NewSystem()
	if shortcuts != nil {
		if err := shortcuts.Start(hotkey.DefaultConfig(), func(action hotkey.Action) {
			switch action {
			case hotkey.Start:
				// Ctrl+Shift+Space toggles dictation and the floating widget together.
				switch service.Status().State {
				case audio.Recording:
					if _, err := service.Stop(); err != nil {
						log.Printf("global toggle stop: %v", err)
					}
					hideWidget()
				case audio.Starting, audio.Stopping:
					// Ignore repeated toggles while a transition is already in progress.
					return
				default:
					if err := service.Start(); err != nil {
						log.Printf("global toggle start: %v", err)
					} else {
						showWhenReady()
					}
				}
			case hotkey.Stop:
				if service.Status().State == audio.Recording {
					if _, err := service.Stop(); err != nil {
						log.Printf("global stop shortcut: %v", err)
					}
					hideWidget()
				}
			}
		}); err != nil {
			log.Fatalf("start global dictation shortcuts: %v", err)
		}
		a.OnShutdown(func() {
			if err := shortcuts.Close(); err != nil {
				log.Printf("unregister global dictation shortcuts: %v", err)
			}
		})
	}

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

func prepareDataDir() string {
	report, err := appdata.Prepare()
	if err != nil {
		log.Printf("Taypza data migration: %v", err)
	} else if len(report.Migrated) > 0 {
		log.Printf("Taypza migrated %d legacy data file(s); legacy directories were left untouched", len(report.Migrated))
	}
	if runtime.GOOS != "windows" {
		return ""
	}
	dataDir := report.DataDir
	if dataDir == "" {
		var dirErr error
		dataDir, dirErr = appdata.Dir()
		if dirErr != nil {
			log.Printf("Taypza data directory: %v", dirErr)
			return ""
		}
	}
	webviewDir := filepath.Join(dataDir, "webview2")
	if err := os.MkdirAll(webviewDir, 0o700); err != nil {
		log.Printf("Taypza WebView2 data directory: %v", err)
		return ""
	}
	return webviewDir
}

func appIcon() []byte {
	icon, err := assets.ReadFile("assets/taypza-app-icon.png")
	if err != nil {
		log.Printf("load Taypza application icon: %v", err)
		return nil
	}
	return icon
}
