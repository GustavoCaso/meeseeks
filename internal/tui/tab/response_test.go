package tab

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/api"
	"github.com/GustavoCaso/meeseeks/internal/tui/messages"
)

func newTestAPIClient(t *testing.T, handler http.HandlerFunc) *api.Client {
	t.Helper()

	var dir string
	if runtime.GOOS == "windows" {
		dir = t.TempDir()
	} else {
		var err error
		//nolint:usetesting // Keep Unix socket path short for macOS 104-byte limit.
		dir, err = os.MkdirTemp("/tmp", "msk-tui-*")
		if err != nil {
			t.Fatalf("failed to create temp dir: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
	}

	sockPath := filepath.Join(dir, "test.sock")
	listener, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("failed to listen on unix socket: %v", err)
	}

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: time.Second,
	}
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
	})

	return api.NewClient(sockPath)
}

func writeJSONResponse(t *testing.T, w http.ResponseWriter, resp api.Response) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		t.Errorf("failed to encode response: %v", err)
	}
}

func TestResponseError(t *testing.T) {
	t.Parallel()

	transportErr := errors.New("connection refused")
	tests := []struct {
		name    string
		resp    *api.Response
		err     error
		wantErr string
	}{
		{
			name:    "transport error takes precedence",
			resp:    &api.Response{Success: false, Error: "ignored"},
			err:     transportErr,
			wantErr: "connection refused",
		},
		{
			name:    "nil response",
			resp:    nil,
			wantErr: "empty response from daemon",
		},
		{
			name:    "refused with message",
			resp:    &api.Response{Success: false, Error: "already running"},
			wantErr: "already running",
		},
		{
			name:    "refused without message",
			resp:    &api.Response{Success: false},
			wantErr: "daemon refused request",
		},
		{
			name: "success",
			resp: &api.Response{Success: true},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := responseError(tc.resp, tc.err)
			if tc.wantErr == "" {
				if got != nil {
					t.Fatalf("expected nil error, got %v", got)
				}
				return
			}
			if got == nil || got.Error() != tc.wantErr {
				t.Fatalf("expected error %q, got %v", tc.wantErr, got)
			}
		})
	}
}

func TestConfigSaveConfig_RefusedReload(t *testing.T) {
	t.Parallel()

	client := newTestAPIClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reload" {
			http.NotFound(w, r)
			return
		}
		writeJSONResponse(t, w, api.Response{
			Success: false,
			Error:   "invalid configuration",
		})
	})

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	cfg := NewConfig(client, configPath)
	cfg.textarea.SetValue("programs: []\n")

	msg := cfg.saveConfig()()
	saved, ok := msg.(configSavedMsg)
	if !ok {
		t.Fatalf("expected configSavedMsg, got %T", msg)
	}
	if saved.Success {
		t.Fatal("expected save failure when reload is refused")
	}
	if !strings.Contains(saved.Error, "invalid configuration") {
		t.Fatalf("expected reload error message, got %q", saved.Error)
	}
}

func TestProgramsActions_RefusedResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		handler func(t *testing.T, w http.ResponseWriter, r *http.Request)
		run     func(p *Programs) messages.SetStatusBarMsg
		wantErr string
		wantMsg string
	}{
		{
			name: "start refused",
			handler: func(t *testing.T, w http.ResponseWriter, _ *http.Request) {
				writeJSONResponse(t, w, api.Response{Success: false, Error: "already running"})
			},
			run: func(p *Programs) messages.SetStatusBarMsg {
				return p.startProgram("web")().(messages.SetStatusBarMsg)
			},
			wantErr: "already running",
		},
		{
			name: "stop refused",
			handler: func(t *testing.T, w http.ResponseWriter, _ *http.Request) {
				writeJSONResponse(t, w, api.Response{Success: false, Error: "not running"})
			},
			run: func(p *Programs) messages.SetStatusBarMsg {
				return p.stopProgram("web")().(messages.SetStatusBarMsg)
			},
			wantErr: "not running",
		},
		{
			name: "restart stop refused",
			handler: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/stop" {
					writeJSONResponse(t, w, api.Response{Success: false, Error: "stop refused"})
					return
				}
				t.Errorf("unexpected request to %s after stop was refused", r.URL.Path)
				writeJSONResponse(t, w, api.Response{Success: true})
			},
			run: func(p *Programs) messages.SetStatusBarMsg {
				return p.restartProgram("web")().(messages.SetStatusBarMsg)
			},
			wantErr: "stop refused",
		},
		{
			name: "restart start refused",
			handler: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/stop" {
					writeJSONResponse(t, w, api.Response{Success: true})
					return
				}
				writeJSONResponse(t, w, api.Response{Success: false, Error: "start refused"})
			},
			run: func(p *Programs) messages.SetStatusBarMsg {
				return p.restartProgram("web")().(messages.SetStatusBarMsg)
			},
			wantErr: "start refused",
		},
		{
			name: "start succeeds",
			handler: func(t *testing.T, w http.ResponseWriter, _ *http.Request) {
				writeJSONResponse(t, w, api.Response{Success: true})
			},
			run: func(p *Programs) messages.SetStatusBarMsg {
				return p.startProgram("web")().(messages.SetStatusBarMsg)
			},
			wantMsg: "web started successfully",
		},
		{
			name: "stop succeeds",
			handler: func(t *testing.T, w http.ResponseWriter, _ *http.Request) {
				writeJSONResponse(t, w, api.Response{Success: true})
			},
			run: func(p *Programs) messages.SetStatusBarMsg {
				return p.stopProgram("web")().(messages.SetStatusBarMsg)
			},
			wantMsg: "web stopped successfully",
		},
		{
			name: "restart succeeds",
			handler: func(t *testing.T, w http.ResponseWriter, _ *http.Request) {
				writeJSONResponse(t, w, api.Response{Success: true})
			},
			run: func(p *Programs) messages.SetStatusBarMsg {
				return p.restartProgram("web")().(messages.SetStatusBarMsg)
			},
			wantMsg: "web restarted successfully",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			client := newTestAPIClient(t, func(w http.ResponseWriter, r *http.Request) {
				tc.handler(t, w, r)
			})
			p, ok := NewPrograms(client).(*Programs)
			if !ok {
				t.Fatal("unexpected tab type")
			}

			got := tc.run(p)
			if tc.wantErr != "" {
				if got.Err == nil || got.Err.Error() != tc.wantErr {
					t.Fatalf("expected error %q, got %v", tc.wantErr, got.Err)
				}
				if got.Message != "" {
					t.Fatalf("expected empty status message on error, got %q", got.Message)
				}
				return
			}
			if got.Err != nil {
				t.Fatalf("unexpected error: %v", got.Err)
			}
			if got.Message != tc.wantMsg {
				t.Fatalf("expected message %q, got %q", tc.wantMsg, got.Message)
			}
		})
	}
}
