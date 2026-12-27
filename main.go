package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed LICENSE
var licenseText string

//go:embed NOTICE
var noticeText string

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--license":
			fmt.Print(noticeText, "\n", licenseText)
			return
		case "headless":
			os.Exit(runHeadless(context.Background(), os.Args[2:]))
		case nativeWindowCommand:
			os.Exit(runNativeWindow())
		}
	}

	// Create an instance of the app structure
	app := NewApp()
	exitWatchdog := newWindowCloseExitWatchdog(30*time.Second, os.Exit)

	// Create application with options
	err := wails.Run(&options.App{
		Title:  "Power Mine",
		Width:  1180,
		Height: 760,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 27, G: 38, B: 54, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		OnBeforeClose:    exitWatchdog.beforeClose,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
