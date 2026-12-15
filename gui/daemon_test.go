package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/login"
	"github.com/GustavoCaso/meeseeks/internal/server"
)

type launchctlResult struct {
	out string
	err error
}

// fakeLaunchctl answers launchctl calls from results, keyed by the space-joined
// arguments, and records every call.
type fakeLaunchctl struct {
	results map[string]launchctlResult
	calls   []string
	onCall  func()
}

func (f *fakeLaunchctl) run(_ context.Context, args ...string) (string, error) {
	call := strings.Join(args, " ")
	f.calls = append(f.calls, call)
	if f.onCall != nil {
		f.onCall()
	}
	result, ok := f.results[call]
	if !ok {
		return "", fmt.Errorf("unexpected launchctl %s", call)
	}
	return result.out, result.err
}

func kickstartCall() string {
	return fmt.Sprintf("kickstart gui/%d/%s", os.Getuid(), login.LaunchAgentLabel)
}

func bootstrapCall() string {
	return fmt.Sprintf("bootstrap gui/%d %s", os.Getuid(), login.LaunchAgentPath())
}

func printCall() string {
	return fmt.Sprintf("print gui/%d/%s", os.Getuid(), login.LaunchAgentLabel)
}

const notFound = `Could not find service "com.meeseeks" in domain for user gui: 501`

func newDaemonService(
	client *fakeClient,
	results map[string]launchctlResult,
) (*Service, *fakeLaunchctl) {
	ctl := &fakeLaunchctl{results: results}
	service := NewService(client, "")
	service.launchctl = ctl.run
	return service, ctl
}

func TestRefreshIncludesDaemonPID(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "meeseeks.pid")
	if err := os.WriteFile(pidFile, []byte("4242\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	online := NewService(&fakeClient{}, pidFile)
	online.refresh(t.Context())
	if got := online.Snapshot(); !got.Online || got.PID != 4242 {
		t.Fatalf("online snapshot = %+v", got)
	}
	offline := NewService(
		&fakeClient{statsErr: errors.New("meeseeks server not running (socket not found)")},
		pidFile,
	)
	offline.refresh(t.Context())
	if got := offline.Snapshot(); got.Online || got.PID != 0 {
		t.Fatalf("offline snapshot = %+v", got)
	}
}

func TestReloadAnnouncesSuccess(t *testing.T) {
	client := &fakeClient{reloadResp: &server.Response{Success: true}}
	service := NewService(client, "")
	var events []string
	service.emit = func(name string, _ any) { events = append(events, name) }

	if err := service.Reload(); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(events, eventReloaded) {
		t.Fatalf("events = %v, want %q", events, eventReloaded)
	}

	events = nil
	client.reloadResp = &server.Response{Success: false, Error: "boom"}
	if err := service.Reload(); err == nil {
		t.Fatal("Reload() error = nil")
	}
	if slices.Contains(events, eventReloaded) {
		t.Fatalf("events = %v after a failed reload", events)
	}
}

func TestReloadReturnsDaemonError(t *testing.T) {
	client := &fakeClient{
		reloadResp: &server.Response{Success: false, Error: "failed to load config: boom"},
	}
	err := NewService(client, "").Reload()
	if err == nil || err.Error() != "failed to load config: boom" || client.reloadTimeout != "5s" {
		t.Fatalf("Reload() error = %v, timeout = %q", err, client.reloadTimeout)
	}
}

func TestStopDaemonShutsDownAndWaits(t *testing.T) {
	client := &fakeClient{}
	service, ctl := newDaemonService(client, nil)
	if err := service.StopDaemon(); err != nil {
		t.Fatal(err)
	}
	if client.shutdownCalls != 1 || client.waitCalls != 1 || len(ctl.calls) != 0 {
		t.Fatalf(
			"shutdowns=%d waits=%d launchctl=%v",
			client.shutdownCalls,
			client.waitCalls,
			ctl.calls,
		)
	}
}

func TestStopDaemonReturnsShutdownError(t *testing.T) {
	client := &fakeClient{shutdownErr: errors.New("meeseeks server not running (socket not found)")}
	err := NewService(client, "").StopDaemon()
	if err == nil || err.Error() != "meeseeks server not running (socket not found)" ||
		client.waitCalls != 0 {
		t.Fatalf("err = %v waits = %d", err, client.waitCalls)
	}
}

func TestStopDaemonReportsStopTimeout(t *testing.T) {
	client := &fakeClient{waitErr: context.DeadlineExceeded}
	err := NewService(client, "").StopDaemon()
	if err == nil ||
		err.Error() != "the daemon did not stop within 1m0s: context deadline exceeded" {
		t.Fatalf("StopDaemon() error = %v", err)
	}
}

func TestWaitExit(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if err := waitExit(t.Context(), cmd.Process.Pid); err != nil {
		t.Fatalf("exited process: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := waitExit(ctx, os.Getpid()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("live process: %v", err)
	}
}

func TestStartDaemonKickstartsAgent(t *testing.T) {
	service, ctl := newDaemonService(&fakeClient{}, map[string]launchctlResult{kickstartCall(): {}})
	if err := service.StartDaemon(); err != nil {
		t.Fatal(err)
	}
	if want := []string{kickstartCall()}; !reflect.DeepEqual(ctl.calls, want) {
		t.Fatalf("calls = %v, want %v", ctl.calls, want)
	}
}

func TestStartDaemonBootstrapsWhenServiceNotFound(t *testing.T) {
	service, ctl := newDaemonService(&fakeClient{}, map[string]launchctlResult{
		kickstartCall(): {out: notFound, err: errors.New("exit status 113")},
		bootstrapCall(): {},
	})
	if err := service.StartDaemon(); err != nil {
		t.Fatal(err)
	}
	if want := []string{kickstartCall(), bootstrapCall()}; !reflect.DeepEqual(ctl.calls, want) {
		t.Fatalf("calls = %v, want %v", ctl.calls, want)
	}
}

func TestStartDaemonExplainsUnloadableAgent(t *testing.T) {
	service, _ := newDaemonService(&fakeClient{}, map[string]launchctlResult{
		kickstartCall(): {out: notFound, err: errors.New("exit status 113")},
		bootstrapCall(): {
			out: "Bootstrap failed: 5: Input/output error",
			err: errors.New("exit status 5"),
		},
	})
	want := "the meeseeks launch agent could not be loaded (Bootstrap failed: 5: Input/output error); " +
		"run meeseeks start-at-login enable in a terminal"
	if err := service.StartDaemon(); err == nil || err.Error() != want {
		t.Fatalf("StartDaemon() error = %v", err)
	}
}

func TestStartDaemonReportsKickstartFailure(t *testing.T) {
	service, ctl := newDaemonService(&fakeClient{}, map[string]launchctlResult{
		kickstartCall(): {
			out: "Could not kickstart service: 119: Service is disabled",
			err: errors.New("exit status 1"),
		},
	})
	err := service.StartDaemon()
	if err == nil ||
		err.Error() != "launchctl kickstart failed: Could not kickstart service: 119: Service is disabled" ||
		len(ctl.calls) != 1 {
		t.Fatalf("err = %v calls = %v", err, ctl.calls)
	}
	service, _ = newDaemonService(&fakeClient{}, map[string]launchctlResult{
		kickstartCall(): {err: errors.New("exit status 1")},
	})
	if err = service.StartDaemon(); err == nil ||
		err.Error() != "launchctl kickstart failed: exit status 1" {
		t.Fatalf("empty output: err = %v", err)
	}
}

func TestStartDaemonWithoutLaunchctlNeverRunsIt(t *testing.T) {
	err := NewService(&fakeClient{}, "").StartDaemon()
	if err == nil || err.Error() != "launchctl kickstart failed: launchctl is not configured" {
		t.Fatalf("StartDaemon() error = %v", err)
	}
}

func TestWaitOnlineTimesOut(t *testing.T) {
	service := NewService(
		&fakeClient{statsErr: errors.New("meeseeks server not running (socket not found)")},
		"",
	)
	service.startTimeout = 50 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), service.startTimeout)
	defer cancel()
	want := "the daemon did not answer within 50ms of starting; check meeseeks.error.log next to config.yaml"
	if err := service.waitOnline(ctx); err == nil || err.Error() != want {
		t.Fatalf("waitOnline() error = %v", err)
	}
}

func TestRestartDaemonStopsThenStarts(t *testing.T) {
	client := &fakeClient{}
	service, ctl := newDaemonService(client, map[string]launchctlResult{
		printCall():     {},
		kickstartCall(): {},
	})
	waitsAtKickstart := -1
	ctl.onCall = func() { waitsAtKickstart = client.waitCalls }
	if err := service.RestartDaemon(); err != nil {
		t.Fatal(err)
	}
	if client.shutdownCalls != 1 || waitsAtKickstart != 1 || len(ctl.calls) != 2 {
		t.Fatalf(
			"shutdowns=%d waitsAtKickstart=%d calls=%v",
			client.shutdownCalls,
			waitsAtKickstart,
			ctl.calls,
		)
	}
}

func TestRestartDaemonGivesStartItsOwnBudget(t *testing.T) {
	client := &fakeClient{waitDelay: 80 * time.Millisecond}
	service, _ := newDaemonService(client, map[string]launchctlResult{
		printCall():     {},
		kickstartCall(): {},
	})
	service.stopTimeout = 100 * time.Millisecond
	service.startTimeout = time.Second
	run := service.launchctl
	var startBudget time.Duration
	service.launchctl = func(ctx context.Context, args ...string) (string, error) {
		if deadline, ok := ctx.Deadline(); ok {
			startBudget = time.Until(deadline)
		}
		return run(ctx, args...)
	}
	if err := service.RestartDaemon(); err != nil {
		t.Fatal(err)
	}
	// The stop used most of its 100ms; the start must still get close to its full second.
	if startBudget < 900*time.Millisecond {
		t.Fatalf("start budget = %s, want close to %s", startBudget, service.startTimeout)
	}
}

func TestRestartDaemonKeepsDaemonRunningWithoutLaunchAgent(t *testing.T) {
	t.Setenv("MEESEEKS_TEST_LOGIN_DIR", t.TempDir())
	client := &fakeClient{}
	service, _ := newDaemonService(client, map[string]launchctlResult{
		printCall(): {out: notFound, err: errors.New("exit status 113")},
	})
	err := service.RestartDaemon()
	if err == nil || !strings.Contains(err.Error(), "not installed") || client.shutdownCalls != 0 {
		t.Fatalf("err = %v shutdowns = %d", err, client.shutdownCalls)
	}
}

func TestRestartDaemonBootstrapsAnUnloadedLaunchAgent(t *testing.T) {
	t.Setenv("MEESEEKS_TEST_LOGIN_DIR", t.TempDir())
	if err := os.WriteFile(login.LaunchAgentPath(), []byte("plist"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := &fakeClient{}
	service, ctl := newDaemonService(client, map[string]launchctlResult{
		printCall():     {out: notFound, err: errors.New("exit status 113")},
		kickstartCall(): {out: notFound, err: errors.New("exit status 113")},
		bootstrapCall(): {},
	})
	if err := service.RestartDaemon(); err != nil {
		t.Fatal(err)
	}
	if client.shutdownCalls != 1 || len(ctl.calls) != 3 {
		t.Fatalf("shutdowns = %d calls = %v", client.shutdownCalls, ctl.calls)
	}
}

func TestRestartDaemonDoesNotStartWhenStopFails(t *testing.T) {
	client := &fakeClient{shutdownErr: errors.New("meeseeks server not running (socket not found)")}
	service, ctl := newDaemonService(client, map[string]launchctlResult{printCall(): {}})
	err := service.RestartDaemon()
	if err == nil || err.Error() != "meeseeks server not running (socket not found)" ||
		len(ctl.calls) != 1 {
		t.Fatalf("err = %v calls = %v", err, ctl.calls)
	}
}

func TestRunLaunchctlReportsMissingService(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchctl exists only on macOS")
	}
	// print is read-only and the label does not exist, so this never touches a real agent.
	out, err := runLaunchctl(
		t.Context(),
		"print",
		fmt.Sprintf("gui/%d/com.meeseeks.gui-test.missing", os.Getuid()),
	)
	if err == nil || !strings.Contains(out, serviceNotFound) {
		t.Fatalf("out = %q, err = %v", out, err)
	}
}
