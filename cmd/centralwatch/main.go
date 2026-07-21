package main

import (
	"embed"
	"log"
	"os"
	"os/signal"

	"CentralWatch/internal/app"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	application, err := app.New("")
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 1 && os.Args[1] == "--background" {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		<-stop
		application.Shutdown(nil)
		return
	}
	if err := wails.Run(&options.App{
		Title: "CentralWatch",
		// Wails centres normal windows on Windows. Keep the initial size compact
		// while retaining the standard title-bar maximise/full-screen controls.
		Width: 1100, Height: 720, MinWidth: 900, MinHeight: 600,
		WindowStartState: options.Normal,
		AssetServer: &assetserver.Options{Assets: assets},
		OnShutdown:  application.Shutdown,
		Bind:        []any{application},
	}); err != nil {
		log.Fatal(err)
	}
}
