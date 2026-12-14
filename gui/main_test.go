package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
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
