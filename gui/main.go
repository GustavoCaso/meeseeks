// Command gui is the Meeseeks desktop app. It is a client of the Meeseeks daemon.
package main

import (
	"embed"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/GustavoCaso/meeseeks/internal/server"
)

//go:embed all:frontend
var frontendFiles embed.FS

//go:embed assets/tray-template.png
var trayIcon []byte

func main() {
	assets, err := fs.Sub(frontendFiles, "frontend")
	if err != nil {
		log.Fatal(err)
	}

	dir := configDir()
	client := server.NewClient(filepath.Join(dir, "meeseeks.sock"))
	service := NewService(client, filepath.Join(dir, "meeseeks.pid"))
	service.launchctl = runLaunchctl
	editor := NewConfigEditor(filepath.Join(dir, "config.yaml"), service.Reload)

	app := application.New(application.Options{
		Name:        "Meeseeks",
		Description: "Desktop client for the Meeseeks process manager",
		Services: []application.Service{
			application.NewService(service),
			application.NewService(editor),
		},
		Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Mac: application.MacOptions{
			ActivationPolicy: application.ActivationPolicyAccessory,
		},
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "main",
		Title:     "Meeseeks",
		Width:     1120,
		Height:    760,
		MinWidth:  860,
		MinHeight: 560,
		URL:       "/",
	})
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		service.pauseLogs()
		window.Hide()
		event.Cancel()
	})

	openWindow := func() {
		service.resumeLogs()
		window.Show()
		window.Focus()
		app.Event.Emit(eventShown)
	}

	menu := app.NewMenu()
	menu.Add("Open Meeseeks").OnClick(func(*application.Context) { openWindow() })
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { app.Quit() })

	tray := app.SystemTray.New()
	tray.SetTemplateIcon(trayIcon)
	tray.SetLabel(trayLabel(Snapshot{}))
	tray.SetMenu(menu)

	service.onState = func(snapshot Snapshot) { tray.SetLabel(trayLabel(snapshot)) }
	service.emit = func(name string, data any) { app.Event.Emit(name, data) }

	if err = app.Run(); err != nil {
		log.Fatal(err)
	}
}

// configDir mirrors getMeeseeksDir in cmd/meeseeks.
func configDir() string {
	if dir := os.Getenv("MEESEEKS_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "meeseeks")
}
