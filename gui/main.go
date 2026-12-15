// Command gui is the Meeseeks desktop app. It is a client of the Meeseeks daemon.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/GustavoCaso/meeseeks/internal/login"
	"github.com/GustavoCaso/meeseeks/internal/server"
)

const plutilPath = "/usr/bin/plutil"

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

// configDir mirrors getMeeseeksDir in cmd/meeseeks, with one addition. An app opened
// from Finder does not inherit the shell's MEESEEKS_CONFIG_DIR, so when it is unset the
// directory saved in the launch agent is used: that is the daemon the agent runs.
func configDir() string {
	if dir := os.Getenv("MEESEEKS_CONFIG_DIR"); dir != "" {
		return dir
	}
	if dir := agentConfigDir(login.LaunchAgentPath()); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "meeseeks")
}

// agentConfigDir returns MEESEEKS_CONFIG_DIR from the launch agent plist at path, or ""
// when the plist is missing or does not set it.
func agentConfigDir(path string) string {
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	out, err := exec.CommandContext(
		context.Background(),
		plutilPath, "-extract", "EnvironmentVariables.MEESEEKS_CONFIG_DIR", "raw", "-o", "-", path,
	).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
