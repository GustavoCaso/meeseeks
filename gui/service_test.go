package main

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/server"
)

type fakeClient struct {
	stopResp    *server.Response
	stopCtxs    []context.Context
	runCalls    int
	followCalls int
	// followBlocks makes FollowLogs wait for its context, like a daemon that has no
	// output to send yet.
	followBlocks bool
	statsData    any

	statsErr      error
	reloadResp    *server.Response
	reloadErr     error
	reloadTimeout string
	reloadCtx     context.Context
	shutdownErr   error
	shutdownCalls int
	waitErr       error
	waitCalls     int
	waitDelay     time.Duration
}

func (f *fakeClient) StatisticsWithoutLogs(context.Context, string) (*server.Response, error) {
	if f.statsErr != nil {
		return nil, f.statsErr
	}
	if f.statsData != nil {
		return &server.Response{Success: true, Data: f.statsData}, nil
	}
	return &server.Response{Success: true, Data: map[string]any{}}, nil
}

func (f *fakeClient) FollowLogs(ctx context.Context, _ string, _ bool, _ chan []byte) error {
	f.followCalls++
	if f.followBlocks {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (f *fakeClient) Stop(ctx context.Context, _, _ string) (*server.Response, error) {
	f.stopCtxs = append(f.stopCtxs, ctx)
	return f.stopResp, nil
}

func (f *fakeClient) RunProgram(context.Context, string, bool) (*server.Response, error) {
	f.runCalls++
	return &server.Response{Success: true}, nil
}

func (f *fakeClient) Reload(ctx context.Context, timeout string) (*server.Response, error) {
	f.reloadCtx = ctx
	f.reloadTimeout = timeout
	return f.reloadResp, f.reloadErr
}

func (f *fakeClient) Shutdown(context.Context) (*server.Response, error) {
	f.shutdownCalls++
	if f.shutdownErr != nil {
		return nil, f.shutdownErr
	}
	return &server.Response{Success: true}, nil
}

func (f *fakeClient) WaitUntilStopped(ctx context.Context) error {
	f.waitCalls++
	select {
	case <-time.After(f.waitDelay):
	case <-ctx.Done():
		return ctx.Err()
	}
	return f.waitErr
}

func TestTrayLabel(t *testing.T) {
	tests := []struct {
		name     string
		snapshot Snapshot
		want     string
	}{
		{name: "offline", snapshot: Snapshot{}, want: "Offline"},
		{name: "idle", snapshot: Snapshot{Online: true}, want: "0 running"},
		{
			name: "running and failed",
			snapshot: Snapshot{Online: true, Programs: []Program{
				{State: stateRunning},
				{State: stateRunning},
				{State: stateError},
				{State: "finished"},
			}},
			want: "2 running · 1 failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := trayLabel(tt.snapshot); got != tt.want {
				t.Fatalf("trayLabel() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDecodeProgramsSortsByName(t *testing.T) {
	programs, err := decodePrograms(map[string]any{
		"web": map[string]any{"program_name": "web", "state": "running", "successful_runs": 2},
		"api": map[string]any{"program_name": "api", "state": "error", "failed_runs": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(programs) != 2 || programs[0].Name != "api" || programs[1].Name != "web" {
		t.Fatalf("unexpected programs: %+v", programs)
	}
	if programs[0].Failed != 1 || programs[1].Successful != 2 {
		t.Fatalf("counts not decoded: %+v", programs)
	}
}

func TestDecodeLogLineStripsTerminalEscapes(t *testing.T) {
	line, ok := decodeLogLine([]byte(`{"message":"\u001b[31mfailed\u001b[0m","is_error":true}`))
	if !ok {
		t.Fatal("line rejected")
	}
	if line.Message != "failed" || !line.IsError {
		t.Fatalf("unexpected line: %+v", line)
	}
}

func TestFollowLogsDoesNotStreamWhilePaused(t *testing.T) {
	client := &fakeClient{}
	service := NewService(client, "")

	service.pauseLogs()
	if err := service.FollowLogs("web", 1); err != nil {
		t.Fatal(err)
	}
	if client.followCalls != 0 {
		t.Fatalf("FollowLogs called %d times while paused", client.followCalls)
	}

	service.resumeLogs()
	if err := service.FollowLogs("web", 2); err != nil {
		t.Fatal(err)
	}
	service.StopLogs()
	if client.followCalls != 1 {
		t.Fatalf("FollowLogs called %d times after resume", client.followCalls)
	}
}

func TestRestartDoesNotRunWhenDaemonRejectsStop(t *testing.T) {
	client := &fakeClient{stopResp: &server.Response{Success: false, Error: "program not found"}}
	service := NewService(client, "")

	err := service.Restart("missing")
	if err == nil || err.Error() != "program not found" {
		t.Fatalf("Restart() error = %v", err)
	}
	if client.runCalls != 0 {
		t.Fatalf("RunProgram called %d times", client.runCalls)
	}
}

func TestRefreshAttachesUsageHistory(t *testing.T) {
	client := &fakeClient{statsData: map[string]any{
		"web": map[string]any{"state": "running", "metrics": map[string]any{
			"process": map[string]any{
				"pid":   42,
				"usage": map[string]any{"cpu_percent": 12.5, "memory_bytes": 2048},
			},
		}},
	}}
	service := NewService(client, "")
	service.update(t.Context(), true)
	service.update(t.Context(), true)
	got := service.Snapshot().Programs[0]
	if !reflect.DeepEqual(got.CPUHistory, []float64{12.5, 12.5}) ||
		!reflect.DeepEqual(got.MemoryHistory, []uint64{2048, 2048}) {
		t.Fatalf("history = %v %v", got.CPUHistory, got.MemoryHistory)
	}

	// A refresh after an action shows the history but does not add a sample.
	service.refresh(t.Context())
	got = service.Snapshot().Programs[0]
	if !reflect.DeepEqual(got.CPUHistory, []float64{12.5, 12.5}) ||
		!reflect.DeepEqual(got.MemoryHistory, []uint64{2048, 2048}) {
		t.Fatalf("history after refresh = %v %v", got.CPUHistory, got.MemoryHistory)
	}
}

func TestStopRestartAndReloadHaveNoDeadline(t *testing.T) {
	ok := &server.Response{Success: true}
	client := &fakeClient{stopResp: ok, reloadResp: ok}
	service := NewService(client, "")

	if err := service.Stop("web"); err != nil {
		t.Fatal(err)
	}
	if err := service.Restart("web"); err != nil {
		t.Fatal(err)
	}
	if err := service.Reload(); err != nil {
		t.Fatal(err)
	}
	for _, ctx := range append(client.stopCtxs, client.reloadCtx) {
		if _, has := ctx.Deadline(); has {
			t.Fatal("action context has a deadline; kill_grace can outlast it")
		}
	}
}

func TestStopLogsCancelsAStreamThatIsStillConnecting(t *testing.T) {
	service := NewService(&fakeClient{followBlocks: true}, "")

	done := make(chan error, 1)
	go func() { done <- service.FollowLogs("quiet", 1) }()

	// StopLogs must not wait for the connection, and it must end it.
	deadline := time.After(2 * time.Second)
	for {
		service.StopLogs()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("FollowLogs() error = %v, want nil for a cancelled stream", err)
			}
			return
		case <-deadline:
			t.Fatal("FollowLogs did not return after StopLogs")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
