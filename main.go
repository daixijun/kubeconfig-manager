package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Wails uses Go's `embed` package to embed the frontend files into the binary.
// Any files in the frontend/dist folder will be embedded into the binary and
// made available to the frontend.
// See https://pkg.go.dev/embed for more information.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Create a new Wails application by providing the necessary options.
	// 'Services' exposes the KubeconfigService methods to the frontend.
	svc := &KubeconfigService{}
	app := application.New(application.Options{
		Name:        "KubeconfigManager",
		Description: "Kubeconfig 管理工具：添加、合并、删除、修改、导出 kubeconfig",
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			// Keep the process (and its system tray) alive after the
			// window is closed; quitting happens via the tray menu.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	// Create a new window with the necessary options.
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Kubeconfig Manager",
		Width:     1100,
		Height:    720,
		MinWidth:  880,
		MinHeight: 560,
		BackgroundColour: application.NewRGB(245, 246, 250),
		URL:              "/",
	})

	// File dialogs attach to the main window as sheets.
	svc.window = window

	// Clicking the dock icon reopens the window after it was closed.
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		window.Show()
		window.Focus()
	})

	// System tray with the context list for quick switching.
	setupTray(app, window)

	// Run the application. This blocks until the application has been exited.
	err := app.Run()

	// If an error occurred while running the application, log it and exit.
	if err != nil {
		log.Fatal(err)
	}
}
