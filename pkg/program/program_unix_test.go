//go:build !windows

package program

// Windows has no Unix permission bits: files always report 0666, and the
// read-only mode of a directory is ignored.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileOutput_CreatesFileOwnerOnly(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	stdoutFile := filepath.Join(tmpDir, "permissions_stdout.log")

	p := New("permission-test", "echo", Args("testing permissions"), StdoutFile(stdoutFile))

	done, err := p.Start(t.Context())
	if err != nil {
		t.Fatalf("Failed to start program: %v", err)
	}
	<-done

	// Check file permissions
	info, err := os.Stat(stdoutFile)
	if err != nil {
		t.Fatalf("Failed to stat stdout file: %v", err)
	}

	// File should be created with 0600 permissions (owner read/write only)
	expectedPerm := os.FileMode(0600)
	if info.Mode().Perm() != expectedPerm {
		t.Fatalf("Expected file permissions %v, got %v", expectedPerm, info.Mode().Perm())
	}
}

func TestFileOutputError_PermissionDenied(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	readOnlyDir := filepath.Join(tmpDir, "readonly")
	err := os.Mkdir(readOnlyDir, 0400) // Read-only directory
	if err != nil {
		t.Fatalf("Failed to create read-only directory: %v", err)
	}

	stdoutFile := filepath.Join(readOnlyDir, "stdout.log")
	p := New("permission-test", "echo", Args("test"), StdoutFile(stdoutFile))

	_, err = p.Start(t.Context())
	if err == nil {
		t.Fatal("Expected error for permission denied, got nil")
	}

	if !strings.Contains(err.Error(), "failed to open stdout file") {
		t.Fatalf("Expected error message to mention stdout file, got: %q", err.Error())
	}
}

func waitForFile(t *testing.T, path string, limit time.Duration) {
	t.Helper()

	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("file %s was not created within %v", path, limit)
}

func readTrimmed(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	return strings.TrimSpace(string(data))
}

func TestShutdown_ForceKillDoesNotOverwriteFinalState(t *testing.T) {
	t.Parallel()

	t.Run("finished while success callback runs", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		readyFile := filepath.Join(dir, "ready")
		callbackFile := filepath.Join(dir, "callback")
		releaseFile := filepath.Join(dir, "release")

		p := New(
			"shutdown-finished-callback",
			"sh",
			Args(
				"-c",
				`trap 'exit 0' TERM; echo ready > "$1"; while true; do sleep 0.05; done`,
				"sh",
				readyFile,
			),
			OnSuccess(&Callback{
				Command: "sh",
				Args: []string{
					"-c",
					`echo "$MEESEEKS_STATUS" > "$1"; while [ ! -f "$2" ]; do sleep 0.05; done`,
					"sh",
					callbackFile,
					releaseFile,
				},
			}),
			Async(),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			_ = os.WriteFile(releaseFile, []byte("go"), 0600)
			<-done
		})

		waitForFile(t, readyFile, 2*time.Second)

		if err := p.Shutdown(100 * time.Millisecond); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		if got := readTrimmed(t, callbackFile); got != "finished" {
			t.Fatalf("callback MEESEEKS_STATUS = %q, want %q", got, "finished")
		}
		if p.State() != StateFinished {
			t.Fatalf(
				"State() = %s, want %s",
				StateToString[p.State()],
				StateToString[StateFinished],
			)
		}

		if err := os.WriteFile(releaseFile, []byte("go"), 0600); err != nil {
			t.Fatalf("WriteFile(release) error = %v", err)
		}
		waitDone(t, done, 2*time.Second)
	})

	t.Run("cancelled while failure callback runs", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		readyFile := filepath.Join(dir, "ready")
		callbackFile := filepath.Join(dir, "callback")
		releaseFile := filepath.Join(dir, "release")

		p := New(
			"shutdown-cancelled-callback",
			"sh",
			Args("-c", `echo ready > "$1"; sleep 30`, "sh", readyFile),
			OnFailure(&Callback{
				Command: "sh",
				Args: []string{
					"-c",
					`echo "$MEESEEKS_STATUS" > "$1"; while [ ! -f "$2" ]; do sleep 0.05; done`,
					"sh",
					callbackFile,
					releaseFile,
				},
			}),
			Async(),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			_ = os.WriteFile(releaseFile, []byte("go"), 0600)
			<-done
		})

		waitForFile(t, readyFile, 2*time.Second)

		if err := p.Shutdown(100 * time.Millisecond); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		if got := readTrimmed(t, callbackFile); got != "cancelled" {
			t.Fatalf("callback MEESEEKS_STATUS = %q, want %q", got, "cancelled")
		}
		if p.State() != StateCancelled {
			t.Fatalf(
				"State() = %s, want %s",
				StateToString[p.State()],
				StateToString[StateCancelled],
			)
		}

		if err := os.WriteFile(releaseFile, []byte("go"), 0600); err != nil {
			t.Fatalf("WriteFile(release) error = %v", err)
		}
		waitDone(t, done, 2*time.Second)
	})
}
