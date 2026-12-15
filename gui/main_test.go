package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// TestFrontendServesBindings checks that the embedded asset server serves the generated
// bindings and the Wails runtime at the paths the frontend imports.
func TestFrontendServesBindings(t *testing.T) {
	assets, err := fs.Sub(frontendFiles, "frontend")
	if err != nil {
		t.Fatal(err)
	}
	handler := application.BundledAssetFileServer(assets)

	for _, path := range []string{
		"/bindings/github.com/GustavoCaso/meeseeks/gui/index.js",
		"/bindings/github.com/GustavoCaso/meeseeks/internal/config/index.js",
		"/wails/runtime.js",
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: status %d, want %d", path, rec.Code, http.StatusOK)
		}
		contentType := rec.Header().Get("Content-Type")
		if !strings.Contains(contentType, "javascript") {
			t.Errorf("GET %s: Content-Type %q, want JavaScript", path, contentType)
		}
	}
}

func TestConfigDirPrefersEnvironmentThenLaunchAgent(t *testing.T) {
	loginDir := t.TempDir()
	t.Setenv("MEESEEKS_TEST_LOGIN_DIR", loginDir)
	t.Setenv("MEESEEKS_CONFIG_DIR", "")
	home := t.TempDir()
	t.Setenv("HOME", home)

	if got, want := configDir(), filepath.Join(home, ".config", "meeseeks"); got != want {
		t.Fatalf("without an agent: configDir() = %q, want %q", got, want)
	}

	agentDir := "/Users/someone/custom meeseeks"
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.meeseeks</string>
    <key>EnvironmentVariables</key>
    <dict>
        <key>MEESEEKS_CONFIG_DIR</key>
        <string>` + agentDir + `</string>
    </dict>
</dict>
</plist>`
	if err := os.WriteFile(
		filepath.Join(loginDir, "com.meeseeks.plist"),
		[]byte(plist),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if got := configDir(); got != agentDir {
		t.Fatalf("with an agent: configDir() = %q, want %q", got, agentDir)
	}

	t.Setenv("MEESEEKS_CONFIG_DIR", "/from/env")
	if got := configDir(); got != "/from/env" {
		t.Fatalf("with the environment set: configDir() = %q", got)
	}
}
