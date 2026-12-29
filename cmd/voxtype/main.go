package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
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
	shortcuts := hotkey.NewSystem()
	if shortcuts != nil {
		if err := shortcuts.Start(hotkey.DefaultConfig(), func(action hotkey.Action) {
			switch action {
			case hotkey.Start:
				if err := service.Start(); err != nil {
					log.Printf("global start shortcut: %v", err)
				}
			case hotkey.Stop:
				if service.Status().State == audio.Recording {
					if _, err := service.Stop(); err != nil {
						log.Printf("global stop shortcut: %v", err)
					}
				}
			}
		}); err != nil {
			log.Fatalf("start global dictation shortcuts: %v", err)
		}
	}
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
	if shortcuts != nil {
		a.OnShutdown(func() {
			if err := shortcuts.Close(); err != nil {
				log.Printf("unregister global dictation shortcuts: %v", err)
			}
		})
	}
	a.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "main",
		Title:     appName,
		Width:     900,
		Height:    650,
		MinWidth:  720,
		MinHeight: 520,
		URL:       "/",
	})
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
