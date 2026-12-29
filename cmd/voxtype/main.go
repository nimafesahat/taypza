package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
	"voxtype/internal/app"
	"voxtype/internal/audio"
	"voxtype/internal/hotkey"
)

//go:embed all:assets
var assets embed.FS

func main() {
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
		Name: "VoiceType", Description: "Offline voice typing",
		Services: []application.Service{application.NewService(service)},
		Assets:   application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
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
		Title:     "VoiceType",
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
