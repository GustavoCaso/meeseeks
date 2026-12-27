package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/api"

	"github.com/GustavoCaso/meeseeks/internal/logger"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
)

// newUnstartedServer returns a server that was created but not started.
func newUnstartedServer(t *testing.T, dir, content string) *Server {
	t.Helper()

	s, err := New(
		filepath.Join(dir, "meeseeks.sock"), writeConfig(t, dir, content), logger.New(),
		2*time.Second,
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return s
}

func TestServer_WaitBeforeStartReturnsAtOnce(t *testing.T) {
	s := newUnstartedServer(t, shortTempDir(t), quickJob)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := s.Wait(ctx); err != nil {
		t.Fatalf("Wait() before Start error = %v", err)
	}
}

func TestServer_RequestsBeforeStartAreRefused(t *testing.T) {
	handler := newUnstartedServer(t, shortTempDir(t), quickJob).newHTTPServer().Handler

	for _, path := range []string{
		"/statistics", "/reload?timeout=1s", "/logs?program=job", "/follow-logs?program=job",
		"/stop?program=job&timeout=1s", "/run-program?program=job",
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		handler.ServeHTTP(recorder, request)

		var resp api.Response
		if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%s: decode %q: %v", path, recorder.Body.String(), err)
		}
		if resp.Success || resp.Error == "" {
			t.Errorf("%s answered %+v before Start, want an error", path, resp)
		}
	}
}

func TestServer_StartAfterStopUsesTheReloadedConfig(t *testing.T) {
	dir := shortTempDir(t)
	s := startStorageServer(t, dir, quickJob, logger.New())

	other := "programs:\n  - name: other\n    command: echo\n"
	writeConfig(t, dir, other)
	resp, err := api.NewClient(s.sockPath).Reload(t.Context(), "1s")
	if err != nil || !resp.Success {
		t.Fatalf("Reload() = %+v, %v", resp, err)
	}
	if err = s.Stop(); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if resp, err = api.NewClient(s.sockPath).Statistics(t.Context(), ""); err == nil {
		t.Fatalf("Statistics() after Stop = %+v, want an error", resp)
	}

	if err = s.Start(t.Context()); err != nil {
		t.Fatalf("second Start() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Stop() })

	// Ask over the socket: reading s.meeseeks directly would pass even if the
	// restarted server no longer answered requests.
	resp, err = api.NewClient(s.sockPath).Statistics(t.Context(), "")
	if err != nil || !resp.Success {
		t.Fatalf("Statistics() after the second Start = %+v, %v", resp, err)
	}
	stats, ok := resp.Data.(map[string]any)
	if _, reloaded := stats["other"]; !ok || !reloaded || len(stats) != 1 {
		t.Fatalf("programs after the second Start = %v, want only the reloaded one", resp.Data)
	}
}

func TestServer_RefusedReloadKeepsTheConfig(t *testing.T) {
	dir := shortTempDir(t)
	s := startStorageServer(t, dir, quickJob, logger.New())
	applied := s.cfg.Load()

	// A reload that reaches the manager while the daemon is stopping.
	if err := s.meeseeks.Shutdown(time.Second); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	writeConfig(t, dir, "programs:\n  - name: other\n    command: echo\n")
	resp, err := api.NewClient(s.sockPath).Reload(t.Context(), "1s")
	if err != nil {
		t.Fatalf("Reload() error = %v", err)
	}

	if resp.Success || resp.Error != meeseeks.ErrShutdown.Error() {
		t.Errorf("Reload() = %+v, want the error %q", resp, meeseeks.ErrShutdown)
	}
	if s.cfg.Load() != applied {
		t.Error("a refused reload replaced the config")
	}
}
