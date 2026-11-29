package program

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOneShot(t *testing.T) {
	t.Parallel()
	t.Run("basic command execution", func(t *testing.T) {
		t.Parallel()
		p := New("echo-test", "echo", Args("hello world"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		output := p.Stdout()
		if !strings.Contains(output, "hello world") {
			t.Fatalf("Expected output to contain 'hello world', got: %q", output)
		}

		if p.Stderr() != "" {
			t.Fatalf("Expected no error output, got: %q", p.Stderr())
		}
	})

	t.Run("exit code handling", func(t *testing.T) {
		t.Parallel()
		p := New("failure-test", "bash", Args("-c", "exit 2"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		errorMessage := p.Stderr()
		if !strings.Contains(errorMessage, "exit status 2") {
			t.Fatalf("Expected errors to contain 'exit status 2', got: %q", errorMessage)
		}
	})

	t.Run("stderr output", func(t *testing.T) {
		t.Parallel()
		p := New("stderr-test", "bash", Args("-c", "echo 'error message' >&2; exit 1"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		if errOutput := p.Stderr(); !strings.Contains(errOutput, "error message") {
			t.Fatalf("Expected stderr to contain 'error message', got: %q", errOutput)
		}
	})
}

func TestCustomIO(t *testing.T) {
	t.Parallel()
	t.Run("custom stdout", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		p := New("stdout-test", "echo", Args("hello custom stdout"), Stdout(&buf))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		if !strings.Contains(buf.String(), "hello custom stdout") {
			t.Fatalf("Custom stdout should contain 'hello custom stdout', got: %q", buf.String())
		}
	})

	t.Run("custom stderr", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		p := New("stderr-test", "bash", Args("-c", "echo 'custom error' >&2; exit 0"), Stderr(&buf))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		if !strings.Contains(buf.String(), "custom error") {
			t.Fatalf("Custom stderr should contain 'custom error', got: %q", buf.String())
		}
	})

	t.Run("custom stdin", func(t *testing.T) {
		t.Parallel()
		input := strings.NewReader("hello from stdin")
		p := New("stdin-test", "cat", Stdin(input))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		if output := p.Stdout(); !strings.Contains(output, "hello from stdin") {
			t.Fatalf("Expected output to contain stdin content, got: %q", output)
		}
	})

	t.Run("custom env vars", func(t *testing.T) {
		t.Parallel()
		p := New("env-test", "bash", Args("-c", "echo $CUSTOM_VAR"), Envs("CUSTOM_VAR=test_value"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		if output := p.Stdout(); !strings.Contains(output, "test_value") {
			t.Fatalf("Expected output to contain env var value, got: %q", output)
		}
	})

	t.Run("file output", func(t *testing.T) {
		t.Parallel()
		tmpFile := filepath.Join(t.TempDir(), "meeseeks_test_output.txt")

		outFile, err := os.Create(tmpFile)
		if err != nil {
			t.Fatalf("Failed to create temp file: %v", err)
		}
		defer outFile.Close()

		p := New("file-test", "echo", Args("write to file"), Stdout(outFile))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		outFile.Close()

		content, err := os.ReadFile(tmpFile)
		if err != nil {
			t.Fatalf("Failed to read temp file: %v", err)
		}

		if !strings.Contains(string(content), "write to file") {
			t.Fatalf("File should contain 'write to file', got: %q", string(content))
		}
	})
}

func TestAsync(t *testing.T) {
	t.Parallel()
	t.Run("background process", func(t *testing.T) {
		t.Parallel()
		p := New(
			"long-test",
			"bash",
			Args("-c", "for i in {1..3}; do echo \"iteration $i\"; sleep 0.1; done"),
			Async(),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		select {
		case <-done:
			// Process completed
		case <-time.After(5 * time.Second):
			t.Fatal("Process failed to complete within timeout")
		}

		output := p.Stdout()
		if !strings.Contains(output, "iteration 1") {
			t.Fatalf("Expected output to contain iteration 1, got: %q", output)
		}
	})

	t.Run("context cancellation", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		p := New(
			"cancel-test",
			"bash",
			Args("-c", "for i in {1..10}; do echo \"loop $i\"; sleep 0.5; done"),
			Async(),
		)

		done, err := p.Start(ctx)
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		cancel()

		select {
		case <-done:
			// Process completed (either finished or error)
		case <-time.After(5 * time.Second):
			t.Fatal("Process was not in the valid state")
		}

		state := StateToString[p.State()]

		if state != "cancelled" {
			t.Fatalf("cancelled programs should have 'cancelled' state, got: %s", state)
		}

		errorMessage := p.Stderr()
		// Context cancellation sends SIGTERM to the process group first. Windows
		// has no signals, so the process only reports an exit status there.
		if runtime.GOOS != "windows" && !strings.Contains(errorMessage, "signal: terminated") {
			t.Fatalf(
				"Expected errorMessage to indicate error or finished after cancellation, got: %q",
				errorMessage,
			)
		}
	})

	t.Run("custom IO with long running", func(t *testing.T) {
		t.Parallel()
		var stdoutBuf, stderrBuf bytes.Buffer

		p := New(
			"io-test",
			"bash",
			Args(
				"-c",
				"echo 'stdout message'; echo 'stderr message' >&2; sleep 0.1; echo 'delayed message'",
			),
			Stdout(&stdoutBuf),
			Stderr(&stderrBuf),
			Async(),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		select {
		case <-done:
			// Process completed
		case <-time.After(5 * time.Second):
			t.Fatal("Process failed to complete within timeout")
		}

		if !strings.Contains(stdoutBuf.String(), "stdout message") ||
			!strings.Contains(stdoutBuf.String(), "delayed message") {
			t.Fatalf("Expected custom stdout to contain messages, got: %q", stdoutBuf.String())
		}

		if !strings.Contains(stderrBuf.String(), "stderr message") {
			t.Fatalf("Expected custom stderr to contain message, got: %q", stderrBuf.String())
		}
	})
}

func TestProgram_RetryConfiguration(t *testing.T) {
	t.Parallel()

	retryCount := 5
	retryDelay := 250 * time.Millisecond

	p := New("config-test",
		"echo",
		Args("test"),
		RetryCount(retryCount),
		RetryDelay(retryDelay),
	)

	if p.RetryCount() != retryCount {
		t.Errorf("RetryCount() = %d, want %d", p.RetryCount(), retryCount)
	}
	if p.RetryDelay() != retryDelay {
		t.Errorf("RetryDelay() = %v, want %v", p.RetryDelay(), retryDelay)
	}
}

func TestProgram_DeadlineConfiguration(t *testing.T) {
	t.Parallel()

	deadline := 5 * time.Second

	p := New("deadline-config-test",
		"echo",
		Args("test"),
		Deadline(deadline),
	)

	if p.Deadline() != deadline {
		t.Errorf("Deadline() = %v, want %v", p.Deadline(), deadline)
	}
}

func TestProgram_DeadlineExceeded(t *testing.T) {
	t.Parallel()

	t.Run("program killed when deadline exceeded", func(t *testing.T) {
		t.Parallel()
		p := New("deadline-test",
			"sleep",
			Args("10"),
			Deadline(200*time.Millisecond),
			Async(),
		)

		start := time.Now()
		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		select {
		case <-done:
		case <-time.After(1 * time.Second):
			t.Fatal("Process was not killed by deadline")
		}

		duration := time.Since(start)

		if duration > 1*time.Second {
			t.Fatalf("Expected program to be killed by deadline (~200ms), took %v", duration)
		}

		state := p.State()
		if state != StateError && state != StateCancelled {
			t.Errorf(
				"Expected state to be Error or Cancelled after deadline, got: %s",
				StateToString[state],
			)
		}

		errorOutput := p.Stderr()
		if !strings.Contains(errorOutput, "signal: killed") &&
			!strings.Contains(errorOutput, "context deadline exceeded") {
			t.Logf("Error output: %q", errorOutput)
		}
	})
}

func TestCallbacks(t *testing.T) {
	t.Parallel()

	t.Run("on success callback is executed", func(t *testing.T) {
		t.Parallel()
		callbackFile := filepath.Join(t.TempDir(), "success.log")
		p := New(
			"callback-success",
			"echo",
			Args("ok"),
			OnSuccess(&Callback{
				Command: "sh",
				Args: []string{
					"-c",
					`echo "$MEESEEKS_PROGRAM:$MEESEEKS_STATUS" > "$1"`,
					"sh",
					callbackFile,
				},
			}),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		content, err := os.ReadFile(callbackFile)
		if err != nil {
			t.Fatalf("Expected success callback file to be written: %v", err)
		}
		if got := strings.TrimSpace(string(content)); got != "callback-success:finished" {
			t.Fatalf("Callback content = %q, want %q", got, "callback-success:finished")
		}
	})

	t.Run("on failure callback is executed", func(t *testing.T) {
		t.Parallel()
		callbackFile := filepath.Join(t.TempDir(), "failure.log")
		p := New(
			"callback-failure",
			"sh",
			Args("-c", "exit 1"),
			OnFailure(&Callback{
				Command: "sh",
				Args: []string{
					"-c",
					`echo "$MEESEEKS_PROGRAM:$MEESEEKS_STATUS:$MEESEEKS_ERROR" > "$1"`,
					"sh",
					callbackFile,
				},
			}),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		content, err := os.ReadFile(callbackFile)
		if err != nil {
			t.Fatalf("Expected failure callback file to be written: %v", err)
		}
		got := strings.TrimSpace(string(content))
		if !strings.HasPrefix(got, "callback-failure:error:") {
			t.Fatalf("Callback content = %q, want prefix %q", got, "callback-failure:error:")
		}
		if got == "callback-failure:error:" {
			t.Fatal("Expected MEESEEKS_ERROR to be set")
		}
	})
}

func TestEdgeCases(t *testing.T) {
	t.Parallel()
	t.Run("command not found", func(t *testing.T) {
		t.Parallel()
		p := New("not-exists", "command_that_does_not_exist")

		_, err := p.Start(t.Context())
		if err == nil {
			t.Fatal("Expected error for non-existent command but got nil")
		}

		errorMessage := p.Stderr()
		// Windows names the variable %PATH%.
		if !strings.Contains(errorMessage, "executable file not found in") {
			t.Fatalf("Expected errorMessage to indicate error, got: %q", errorMessage)
		}
	})

	t.Run("empty command", func(t *testing.T) {
		t.Parallel()
		p := New("empty", "")

		_, err := p.Start(t.Context())
		if err == nil {
			t.Fatal("Expected error for empty command but got nil")
		}
	})

	t.Run("large output handling", func(t *testing.T) {
		t.Parallel()
		// Generate ~100KB of output
		p := New(
			"large-output",
			"bash",
			Args("-c", "for i in {1..5000}; do echo \"line $i of large output\"; done"),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		output := p.Stdout()
		if len(output) < 90000 {
			t.Fatalf("Expected large output, got only %d bytes", len(output))
		}

		if !strings.Contains(output, "line 5000") {
			t.Fatalf("Output should contain final line")
		}
	})

	t.Run("concurrent access", func(t *testing.T) {
		t.Parallel()
		p := New(
			"concurrent-test",
			"bash",
			Args("-c", "for i in {1..20}; do echo \"output $i\"; sleep 0.05; done"),
			Async(),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				for range 5 {
					_ = p.Stdout()
					_ = p.Stderr()
					time.Sleep(30 * time.Millisecond)
				}
			})
		}

		wg.Wait()

		select {
		case <-done:
			// Process completed
		case <-time.After(5 * time.Second):
			t.Fatal("Process failed to complete within timeout")
		}

		if len(p.Stdout()) == 0 {
			t.Fatal("Expected some output from concurrent access test")
		}
	})
}

func TestSend(t *testing.T) {
	t.Parallel()
	t.Run("send data to interactive command", func(t *testing.T) {
		t.Parallel()
		p := New("cat-test", "cat", KeepStdinOpen(), Async())

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		// Send first line
		err = p.Send([]byte("hello world\n"))
		if err != nil {
			t.Fatalf("Failed to send data: %v", err)
		}

		// Send second line
		err = p.Send([]byte("second line\n"))
		if err != nil {
			t.Fatalf("Failed to send second data: %v", err)
		}

		// Close stdin to finish cat
		err = p.CloseStdin()
		if err != nil {
			t.Fatalf("Failed to close stdin: %v", err)
		}

		select {
		case <-done:
			// Process completed
		case <-time.After(5 * time.Second):
			t.Fatal("Process failed to complete within timeout")
		}

		output := p.Stdout()
		if !strings.Contains(output, "hello world") {
			t.Fatalf("Expected output to contain 'hello world', got: %q", output)
		}
		if !strings.Contains(output, "second line") {
			t.Fatalf("Expected output to contain 'second line', got: %q", output)
		}
	})

	t.Run("send with custom stdin and runtime input", func(t *testing.T) {
		t.Parallel()
		initialInput := strings.NewReader("initial input\n")
		p := New("cat-combined", "cat", Stdin(initialInput), KeepStdinOpen(), Async())

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		// Send additional data via Send()
		err = p.Send([]byte("runtime input\n"))
		if err != nil {
			t.Fatalf("Failed to send data: %v", err)
		}

		err = p.CloseStdin()
		if err != nil {
			t.Fatalf("Failed to close stdin: %v", err)
		}

		select {
		case <-done:
			// Process completed
		case <-time.After(5 * time.Second):
			t.Fatal("Process failed to complete within timeout")
		}

		output := p.Stdout()
		if !strings.Contains(output, "initial input") {
			t.Fatalf("Expected output to contain 'initial input', got: %q", output)
		}
		if !strings.Contains(output, "runtime input") {
			t.Fatalf("Expected output to contain 'runtime input', got: %q", output)
		}
	})

	t.Run("send to finished process should error", func(t *testing.T) {
		t.Parallel()
		p := New("echo-finished", "echo", Args("done"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		// Process should be finished now
		if p.State() != StateFinished {
			t.Fatal("Expected process to be finished")
		}

		// Sending to finished process should error
		err = p.Send([]byte("too late\n"))
		if err == nil {
			t.Fatal("Expected error when sending to finished process")
		}
	})
}

func TestMultiplePrograms(t *testing.T) {
	t.Parallel()
	t.Run("run multiple programs", func(t *testing.T) {
		t.Parallel()
		var programs []Program
		for i := range 5 {
			p := New(
				fmt.Sprintf("prog-%d", i),
				"echo",
				Args(fmt.Sprintf("output from program %d", i)),
			)
			programs = append(programs, p)
		}

		for _, p := range programs {
			done, err := p.Start(t.Context())
			if err != nil {
				t.Fatalf("Failed to start program %s: %v", p.Name(), err)
			}
			<-done
		}

		for i, p := range programs {
			output := p.Stdout()
			expected := fmt.Sprintf("output from program %d", i)
			if !strings.Contains(output, expected) {
				t.Fatalf(
					"Program %s: expected output to contain %q, got: %q",
					p.Name(),
					expected,
					output,
				)
			}
		}
	})
}

func TestProgramState(t *testing.T) {
	t.Parallel()
	t.Run("program tracks state correctly", func(t *testing.T) {
		t.Parallel()
		p := New("echo-test", "echo", Args("hello world"))

		if p.State() != StateNotStarted {
			t.Fatalf("Expected initial state to be StateNotStarted, got %v", p.State())
		}

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program %s: %v", p.Name(), err)
		}
		<-done

		if p.State() != StateFinished {
			t.Fatalf("Expected final state to be StateFinished, got %v", p.State())
		}
	})

	t.Run("program tracks error state correctly", func(t *testing.T) {
		t.Parallel()
		p := New("failure-test", "bash", Args("-c", "echo 'before error'; exit 1"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		if p.State() != StateError {
			t.Fatalf("Expected final state to be StateError, got %v", p.State())
		}
	})

	t.Run("cancelled execution state transitions", func(t *testing.T) {
		t.Parallel()

		p := New("state-cancel", "sleep", Args("10"), Async())

		ctx, cancel := context.WithCancel(context.Background())
		done, err := p.Start(ctx)
		if err != nil {
			t.Fatalf("Start() failed: %v", err)
		}

		// Let it start running
		time.Sleep(100 * time.Millisecond)

		// Verify it's running
		if p.State() != StateRunning {
			t.Logf("Warning: State = %v, expected StateRunning before cancellation", p.State())
		}

		// Cancel context
		cancel()

		// Wait with timeout
		select {
		case <-done:
			// Good - process terminated
		case <-time.After(5 * time.Second):
			t.Fatal("Program did not terminate after context cancellation")
		}

		state := p.State()
		// After cancellation, state should be Cancelled, Error, or Finished
		if state == StateRunning || state == StateNotStarted {
			t.Errorf(
				"Final State = %v, should not be Running or NotStarted after cancellation",
				state,
			)
		}
	})
}

func TestProgramStartError(t *testing.T) {
	t.Parallel()

	// Create a program with invalid stdout file path
	invalidPath := filepath.Join(string([]byte{0}), "invalid", "path")
	p := New("setup-error", "echo", Args("test"), StdoutFile(invalidPath))

	ctx := context.Background()
	_, err := p.Start(ctx)
	if err == nil {
		t.Fatal("Start() expected error for invalid file path, got none")
	}

	// State should be StateError after setup failure
	if p.State() != StateError {
		t.Errorf("State = %v, want StateError after setup failure", p.State())
	}
}

func TestProgramStartContextCancelled(t *testing.T) {
	t.Parallel()

	p := New("ctx-cancel-start", "sleep", Args("5"))

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	done, err := p.Start(ctx)
	if err == nil {
		t.Errorf("Start() with cancelled context should return error")
	}

	<-done

	state := p.State()
	if state != StateError {
		t.Errorf(
			"State != StateError, should be in error state. Current state: %s",
			StateToString[state],
		)
	}
}

func TestProgramMultipleStartsWithSetupFailure(t *testing.T) {
	t.Parallel()

	// Create marker file for conditional failure
	tempDir := t.TempDir()
	markerFile := filepath.Join(tempDir, "marker")
	err := os.WriteFile(markerFile, []byte(""), 0600)
	if err != nil {
		t.Fatalf("Failed to create marker file: %v", err)
	}

	// Program that fails on first attempt (nonexistent command)
	// then succeeds after marker is removed
	p := New("multi-start-setup",
		"sh",
		Args("-c", `if [ -f "$1" ]; then exit 1; else echo success; fi`, "sh", markerFile),
	)

	ctx := context.Background()

	// First attempt - should fail
	done1, err := p.Start(ctx)
	if err != nil {
		t.Fatalf("First Start() failed: %v", err)
	}
	<-done1

	if p.State() != StateError {
		t.Errorf("After first run: State = %v, want StateError", p.State())
	}

	// Remove marker to make next attempt succeed
	err = os.Remove(markerFile)
	if err != nil {
		t.Fatalf("Failed to remove marker: %v", err)
	}

	// Second attempt - should succeed
	done2, err := p.Start(ctx)
	if err != nil {
		t.Fatalf("Second Start() failed: %v (should allow retry after error)", err)
	}
	<-done2

	if p.State() != StateFinished {
		t.Errorf("After second run: State = %v, want StateFinished", p.State())
	}
}

func TestShutdown(t *testing.T) {
	t.Parallel()
	t.Run("graceful shutdown of running process", func(t *testing.T) {
		t.Parallel()
		p := New("sleep-test", "sleep", Args("10"), Async())

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		// Test graceful shutdown
		start := time.Now()
		err = p.Shutdown(2 * time.Second)
		duration := time.Since(start)

		if err != nil {
			t.Fatalf("Shutdown failed: %v", err)
		}

		// Should terminate quickly (much less than timeout)
		if duration > 2*time.Second {
			t.Fatalf("Expected quick termination, took %v", duration)
		}

		// Wait for done channel
		select {
		case <-done:
			// Expected
		case <-time.After(3 * time.Second):
			t.Fatal("Process should have signaled done after graceful shutdown")
		}
	})

	t.Run("graceful shutdown with timeout fallback", func(t *testing.T) {
		t.Parallel()
		// Create a process that ignores SIGTERM
		p := New("ignore-sigterm", "bash", Args("-c",
			"trap '' TERM; echo 'started'; while true; do sleep 0.1; done"), Async())

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		// Test graceful shutdown with short timeout - should fall back to force kill
		start := time.Now()
		err = p.Shutdown(300 * time.Millisecond)
		duration := time.Since(start)

		if err != nil {
			t.Fatalf("Shutdown failed: %v", err)
		}

		// Should timeout and force kill (duration should be close to timeout)
		if duration > 400*time.Millisecond {
			t.Fatalf("Expected timeout around 300ms, took %v", duration)
		}

		// Wait for done channel
		select {
		case <-done:
			// Expected
		case <-time.After(1 * time.Second):
			t.Fatal("Process should have signaled done after force kill")
		}
	})

	t.Run("graceful shutdown of already finished process", func(t *testing.T) {
		t.Parallel()
		p := New("echo-test", "echo", Args("hello"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		if p.State() != StateFinished {
			t.Fatalf("Expected process to be finished, got: %v", p.State())
		}

		// Graceful shutdown of finished process should be no-op
		err = p.Shutdown(1 * time.Second)
		if err != nil {
			t.Fatalf("Shutdown of finished process should not error: %v", err)
		}
	})
}

func TestFileOutput(t *testing.T) {
	t.Parallel()
	t.Run("stdout to file", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		stdoutFile := filepath.Join(tmpDir, "stdout.log")

		p := New("stdout-file-test", "echo", Args("hello stdout file"), StdoutFile(stdoutFile))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		// Verify file was created and contains expected content
		content, err := os.ReadFile(stdoutFile)
		if err != nil {
			t.Fatalf("Failed to read stdout file: %v", err)
		}

		if !strings.Contains(string(content), "hello stdout file") {
			t.Fatalf(
				"Expected stdout file to contain 'hello stdout file', got: %q",
				string(content),
			)
		}

		// Verify program's internal Output() still works
		output := p.Stdout()
		if !strings.Contains(output, "hello stdout file") {
			t.Fatalf("Expected program output to contain 'hello stdout file', got: %q", output)
		}
	})

	t.Run("stderr to file", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		stderrFile := filepath.Join(tmpDir, "stderr.log")

		p := New(
			"stderr-file-test",
			"bash",
			Args("-c", "echo 'error message' >&2; exit 0"),
			StderrFile(stderrFile),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		// Verify file was created and contains expected content
		content, err := os.ReadFile(stderrFile)
		if err != nil {
			t.Fatalf("Failed to read stderr file: %v", err)
		}

		if !strings.Contains(string(content), "error message") {
			t.Fatalf("Expected stderr file to contain 'error message', got: %q", string(content))
		}

		// Verify program's internal Error() still works
		errorOutput := p.Stderr()
		if !strings.Contains(errorOutput, "error message") {
			t.Fatalf("Expected program error to contain 'error message', got: %q", errorOutput)
		}
	})

	t.Run("both stdout and stderr to files", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		stdoutFile := filepath.Join(tmpDir, "stdout.log")
		stderrFile := filepath.Join(tmpDir, "stderr.log")

		p := New("dual-file-test", "bash",
			Args("-c", "echo 'stdout message'; echo 'stderr message' >&2"),
			StdoutFile(stdoutFile),
			StderrFile(stderrFile))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		// Verify stdout file
		stdoutContent, err := os.ReadFile(stdoutFile)
		if err != nil {
			t.Fatalf("Failed to read stdout file: %v", err)
		}
		if !strings.Contains(string(stdoutContent), "stdout message") {
			t.Fatalf(
				"Expected stdout file to contain 'stdout message', got: %q",
				string(stdoutContent),
			)
		}

		// Verify stderr file
		stderrContent, err := os.ReadFile(stderrFile)
		if err != nil {
			t.Fatalf("Failed to read stderr file: %v", err)
		}
		if !strings.Contains(string(stderrContent), "stderr message") {
			t.Fatalf(
				"Expected stderr file to contain 'stderr message', got: %q",
				string(stderrContent),
			)
		}
	})

	t.Run("file output with custom writers", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		stdoutFile := filepath.Join(tmpDir, "stdout.log")
		var customBuf bytes.Buffer

		p := New("mixed-output-test", "echo", Args("mixed output test"),
			StdoutFile(stdoutFile),
			Stdout(&customBuf))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		// Verify file output
		fileContent, err := os.ReadFile(stdoutFile)
		if err != nil {
			t.Fatalf("Failed to read stdout file: %v", err)
		}
		if !strings.Contains(string(fileContent), "mixed output test") {
			t.Fatalf("Expected file to contain 'mixed output test', got: %q", string(fileContent))
		}

		// Verify custom writer output
		if !strings.Contains(customBuf.String(), "mixed output test") {
			t.Fatalf(
				"Expected custom buffer to contain 'mixed output test', got: %q",
				customBuf.String(),
			)
		}

		// Verify program's internal output
		if !strings.Contains(p.Stdout(), "mixed output test") {
			t.Fatalf("Expected program output to contain 'mixed output test', got: %q", p.Stdout())
		}
	})

	t.Run("file output with directory creation", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		// Create nested directory structure
		stdoutFile := filepath.Join(tmpDir, "nested", "dir", "stdout.log")

		p := New("nested-dir-test", "echo", Args("directory creation test"), StdoutFile(stdoutFile))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		// Verify file was created in nested directories
		content, err := os.ReadFile(stdoutFile)
		if err != nil {
			t.Fatalf("Failed to read stdout file: %v", err)
		}

		if !strings.Contains(string(content), "directory creation test") {
			t.Fatalf(
				"Expected stdout file to contain 'directory creation test', got: %q",
				string(content),
			)
		}
	})

	t.Run("file output append mode", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		stdoutFile := filepath.Join(tmpDir, "append.log")

		// Write initial content to file
		err := os.WriteFile(stdoutFile, []byte("initial content\n"), 0600)
		if err != nil {
			t.Fatalf("Failed to create initial file: %v", err)
		}

		p := New("append-test", "echo", Args("appended content"), StdoutFile(stdoutFile))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		// Verify file contains both initial and appended content
		content, err := os.ReadFile(stdoutFile)
		if err != nil {
			t.Fatalf("Failed to read stdout file: %v", err)
		}

		contentStr := string(content)
		if !strings.Contains(contentStr, "initial content") {
			t.Fatalf("Expected file to contain 'initial content', got: %q", contentStr)
		}
		if !strings.Contains(contentStr, "appended content") {
			t.Fatalf("Expected file to contain 'appended content', got: %q", contentStr)
		}
	})

	t.Run("file permissions after creation", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Windows has no Unix permission bits; files always report 0666")
		}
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
	})
}

// fileAsDirectory returns a path to a regular file, so creating anything beneath
// it fails on every platform.
func fileAsDirectory(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("Failed to create file: %v", err)
	}
	return path
}

func TestFileOutputError(t *testing.T) {
	t.Parallel()
	t.Run("invalid stdout file path", func(t *testing.T) {
		t.Parallel()
		invalidPath := filepath.Join(fileAsDirectory(t), "dir", "stdout.log")
		p := New("invalid-stdout-test", "echo", Args("test"), StdoutFile(invalidPath))

		_, err := p.Start(t.Context())
		if err == nil {
			t.Fatal("Expected error for invalid stdout file path, got nil")
		}

		if !strings.Contains(err.Error(), "failed to open stdout file") {
			t.Fatalf("Expected error message to mention stdout file, got: %q", err.Error())
		}
	})

	t.Run("invalid stderr file path", func(t *testing.T) {
		t.Parallel()
		invalidPath := filepath.Join(fileAsDirectory(t), "dir", "stderr.log")
		p := New("invalid-stderr-test", "echo", Args("test"), StderrFile(invalidPath))

		_, err := p.Start(t.Context())
		if err == nil {
			t.Fatal("Expected error for invalid stderr file path, got nil")
		}

		if !strings.Contains(err.Error(), "failed to open stderr file") {
			t.Fatalf("Expected error message to mention stderr file, got: %q", err.Error())
		}
	})

	t.Run("permission denied file creation", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Windows ignores the read-only mode of a directory")
		}
		// Create a read-only directory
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
	})
}

func TestFileOutputNotOutput(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	stdoutFile := filepath.Join(tmpDir, "empty_stdout.log")

	// Program that produces no output
	p := New("empty-output-test", "true", StdoutFile(stdoutFile))

	done, err := p.Start(t.Context())
	if err != nil {
		t.Fatalf("Failed to start program: %v", err)
	}
	<-done

	// File should exist but be empty
	info, err := os.Stat(stdoutFile)
	if err != nil {
		t.Fatalf("Expected stdout file to exist: %v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("Expected empty file, got size %d", info.Size())
	}
}

func TestBufferSizeLimit(t *testing.T) {
	t.Parallel()

	t.Run("no limit - unlimited buffer growth", func(t *testing.T) {
		t.Parallel()
		p := New(
			"no-limit-test",
			"bash",
			Args("-c", "for i in {1..1000}; do echo \"line $i of unlimited output\"; done"),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		output := p.Stdout()

		if strings.Contains(output, "truncated due to buffer limit") {
			t.Fatalf("Expected output to not be truncated")
		}
	})

	t.Run("zero buffer limit disables limiting", func(t *testing.T) {
		t.Parallel()
		p := New("zero-limit-test", "bash",
			Args("-c", "for i in {1..100}; do echo \"line $i without limit\"; done"),
			BufferSizeLimit(0))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		output := p.Stdout()

		if strings.Contains(output, "truncated") {
			t.Fatalf("Expected no truncation with zero limit, but found truncation message")
		}
	})

	t.Run("buffer limit triggers truncation", func(t *testing.T) {
		t.Parallel()
		// Buffer limit is byte-based
		bufferLimit := 1000 // 1KB limit
		p := New(
			"limit-test",
			"bash",
			Args(
				"-c",
				"for i in {1..200}; do echo \"line $i with some padding text to make it longer\"; done",
			),
			BufferSizeLimit(bufferLimit),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		output := p.Stdout()

		// Output byte size should not significantly exceed the limit
		// (some overhead from newlines between entries is expected)
		if len(output) > bufferLimit+500 {
			t.Fatalf(
				"Expected output to be limited to ~%d bytes, got %d bytes",
				bufferLimit,
				len(output),
			)
		}

		// Verify we didn't get all 200 lines (would be ~10000 bytes)
		lines := strings.Split(output, "\n")
		if len(lines) >= 200 {
			t.Fatalf("Expected output to be truncated, but got all %d lines", len(lines))
		}
	})

	t.Run("buffer limit applies to error output", func(t *testing.T) {
		t.Parallel()
		// Buffer limit is byte-based
		bufferLimit := 500 // 500 bytes
		p := New(
			"error-limit-test",
			"bash",
			Args(
				"-c",
				"for i in {1..100}; do echo \"error line $i with padding text\" >&2; done; exit 1",
			),
			BufferSizeLimit(bufferLimit),
		)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		errorOutput := p.Stderr()

		// Error output byte size should be limited
		// (some overhead from newlines between entries is expected)
		if len(errorOutput) > bufferLimit+500 {
			t.Fatalf(
				"Expected error output to be limited to ~%d bytes, got %d bytes",
				bufferLimit,
				len(errorOutput),
			)
		}

		// Verify we didn't get all 100 error lines (each line is ~35 bytes, 100 lines would be ~3500 bytes)
		lines := strings.Split(errorOutput, "\n")
		if len(lines) >= 100 {
			t.Fatalf("Expected error output to be truncated, but got all %d lines", len(lines))
		}
	})

	t.Run("buffer limit with custom IO writers", func(t *testing.T) {
		t.Parallel()
		var customBuf bytes.Buffer
		// Buffer limit is byte-based
		bufferLimit := 300 // 300 bytes

		p := New("custom-io-limit-test", "bash",
			Args("-c", "for i in {1..50}; do echo \"custom output line $i\"; done"),
			BufferSizeLimit(bufferLimit),
			Stdout(&customBuf))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		internalOutput := p.Stdout()
		// Internal buffer byte size should be limited
		if len(internalOutput) > bufferLimit*2 {
			t.Fatalf(
				"Expected internal buffer to be limited to ~%d bytes, got %d bytes",
				bufferLimit,
				len(internalOutput),
			)
		}

		customOutput := customBuf.String()
		if !strings.Contains(customOutput, "line 50") {
			t.Fatalf("Expected custom writer to receive all output")
		}

		// Custom writer should have more content than internal buffer
		if len(customOutput) <= len(internalOutput) {
			t.Fatalf("Expected custom writer to have more output than internal buffer")
		}
	})
}

func TestProgram_SubscribeLogs(t *testing.T) {
	t.Parallel()

	t.Run("basic functionality", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		p := New("log-test", "bash",
			Args("-c", "echo 'line1'; echo 'line2'; echo 'line3'"),
			Async())

		logCh := p.SubscribeLogs(ctx, true)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		var received []LogLine
		timeout := time.After(1 * time.Second)

	collectLoop:
		for {
			select {
			case log := <-logCh:
				received = append(received, log)
			case <-done:
				// Program finished, drain remaining logs
				for {
					select {
					case log := <-logCh:
						received = append(received, log)
					default:
						// No more logs to drain
						break collectLoop
					}
				}
			case <-timeout:
				t.Fatal("Timeout waiting for logs")
			}
		}

		if len(received) < 3 {
			t.Fatalf("Expected at least 3 log lines, got %d", len(received))
		}
	})

	t.Run("historical logs", func(t *testing.T) {
		t.Parallel()

		p := New("historical-test", "echo", Args("historical output"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		logCh := p.SubscribeLogs(ctx, true)

		timeout := time.After(1 * time.Second)
		var received []LogLine

	collectLoop:
		for {
			select {
			case log := <-logCh:
				received = append(received, log)
				if len(received) == 1 {
					break collectLoop
				}
			case <-timeout:
				break collectLoop
			}
		}

		if len(received) != 1 {
			t.Fatal("Expected to receive historical logs")
		}
	})

	t.Run("multiple subscribers", func(t *testing.T) {
		t.Parallel()

		p := New("multi-sub-test", "bash",
			Args("-c", "for i in {1..5}; do echo \"message $i\"; sleep 0.05; done"),
			Async())

		ctx1, cancel1 := context.WithCancel(t.Context())
		ctx2, cancel2 := context.WithCancel(t.Context())
		ctx3, cancel3 := context.WithCancel(t.Context())

		logCh1 := p.SubscribeLogs(ctx1, true)
		logCh2 := p.SubscribeLogs(ctx2, true)
		logCh3 := p.SubscribeLogs(ctx3, true)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		var wg sync.WaitGroup
		var mu sync.Mutex
		allReceived := make([][]LogLine, 3)

		collectFunc := func(id int, ch <-chan LogLine) {
			defer wg.Done()
			timeout := time.After(3 * time.Second)
			for {
				select {
				case log, ok := <-ch:
					if !ok {
						return
					}
					mu.Lock()
					allReceived[id] = append(allReceived[id], log)
					mu.Unlock()
				case <-timeout:
					return
				}
			}
		}

		wg.Add(3)
		go collectFunc(0, logCh1)
		go collectFunc(1, logCh2)
		go collectFunc(2, logCh3)

		<-done

		cancel1()
		cancel2()
		cancel3()
		wg.Wait()

		for i, logs := range allReceived {
			if len(logs) != 5 {
				t.Errorf("Subscriber %d received %d logs, expected 5", i, len(logs))
			}
		}
	})

	t.Run("context cancellation", func(t *testing.T) {
		t.Parallel()

		p := New("cancel-sub-test", "bash",
			Args("-c", "for i in {1..100}; do echo \"line $i\"; sleep 0.05; done"),
			Async())

		ctx, cancel := context.WithCancel(t.Context())
		logCh := p.SubscribeLogs(ctx, true)

		_, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		receivedCount := 0
		timeout := time.After(1 * time.Second)
		for receivedCount < 3 {
			select {
			case <-logCh:
				receivedCount++
			case <-timeout:
				t.Fatal("Timeout waiting for initial logs")
			}
		}

		cancel()

		// Channel should be closed
		_, ok := <-logCh
		if ok {
			t.Error("Expected channel to be closed after context cancellation")
		}

		shutdownErr := p.Shutdown(1 * time.Second)
		if shutdownErr != nil {
			t.Fatalf("Error shutting down the program %s", shutdownErr.Error())
		}
	})

	t.Run("program finishes continues streaming", func(t *testing.T) {
		t.Parallel()

		p := New("finish-stream-test", "echo", Args("finish test"), Async())

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		logCh := p.SubscribeLogs(ctx, true)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		<-done

		_, ok := <-logCh
		if !ok {
			t.Error("Expected channel to remain open after program finishes (tail -f behavior)")
		}

		// Explicitly cancel context
		cancel()
	})

	t.Run("stdout and stderr distinction", func(t *testing.T) {
		t.Parallel()

		p := New("stdout-stderr-test", "bash",
			Args("-c", "echo 'stdout message'; echo 'stderr message' >&2; echo 'stdout message 2'"),
			Async())

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		logCh := p.SubscribeLogs(ctx, true)

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}

		var sdoutLogs []LogLine
		var stderrLogs []LogLine
		timeout := time.After(1 * time.Second)

	collectLoop:
		for {
			select {
			case log := <-logCh:
				if log.IsError {
					stderrLogs = append(stderrLogs, log)
				} else {
					sdoutLogs = append(sdoutLogs, log)
				}
			case <-done:
				// Drain remaining logs
				for {
					select {
					case log := <-logCh:
						if log.IsError {
							stderrLogs = append(stderrLogs, log)
						} else {
							sdoutLogs = append(sdoutLogs, log)
						}
					default:
						break collectLoop
					}
				}
			case <-timeout:
				t.Fatal("Timeout collecting logs")
			}
		}

		if len(stderrLogs) != 1 {
			t.Fatal("Did not receive stderr message")
		}

		if !strings.Contains(stderrLogs[0].Message, "stderr") {
			t.Fatalf(
				"Did not receive correct stderr message. Expected \"stderr message\" got: %s",
				stderrLogs[0].Message,
			)
		}

		if len(sdoutLogs) != 2 {
			t.Fatal("Did not receive stdout messages")
		}

		for _, log := range sdoutLogs {
			if strings.Contains(log.Message, "stderr") {
				t.Fatal("Did not receive correct stdout message. Message conatins stderr")
			}
		}
	})

	t.Run("subscribe to previous logs disabled", func(t *testing.T) {
		t.Parallel()

		p := New("no-previous-test", "echo", Args("historical output"))

		done, err := p.Start(t.Context())
		if err != nil {
			t.Fatalf("Failed to start program: %v", err)
		}
		<-done

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		logCh := p.SubscribeLogs(ctx, false)

		timeout := time.After(500 * time.Millisecond)
		select {
		case <-logCh:
			t.Fatal("Should not receive historical logs when subscribeToPreviousLogs is false")
		case <-timeout:
			// Expected - no logs received
		}
	})
}

func TestProgram_String(t *testing.T) {
	t.Parallel()

	duration := 1 * time.Second

	p := New("test", "bash",
		Args("-c", "echo hello"),
		Interval(duration),
		InitialDelay(duration),
		RetryCount(3),
		RetryDelay(duration),
		Deadline(duration),
		Envs("FOO=bar"),
		StdoutFile("/tmp/out.log"),
		StderrFile("/tmp/err.log"),
		KeepStdinOpen(),
		BufferSizeLimit(1024),
		OnSuccess(&Callback{
			Command: "echo",
			Args:    []string{"success"},
		}),
		OnFailure(&Callback{
			Command: "echo",
			Args:    []string{"failed"},
		}),
	)

	expected := "name: test, command: bash, arguments: (-c, echo hello), interval: 1s, initial delay: 1s, retry count: 3, retry delay: 1s, deadline: 1s, env: (FOO=bar), stdout file: /tmp/out.log, stderr file: /tmp/err.log, keep stdin open: true, buffer limit: 1024, success callback: echo [success], failure callback: echo [failed]"

	if p.String() != expected {
		t.Fatalf(
			"String() did not returned expected output. expected: %q, got: %q",
			expected,
			p.String(),
		)
	}
}

func TestProgramStartConcurrentCalls(t *testing.T) {
	t.Parallel()

	// Use a long-running command to ensure state stays Running
	// while all goroutines attempt to start
	p := New("concurrent-start-race", "sleep", Args("1"))

	ctx := t.Context()

	numGoroutines := 10

	// Synchronize all goroutines to start at the same time
	startBarrier := make(chan struct{})

	var wg sync.WaitGroup
	errors := make(chan error, numGoroutines)
	successes := make(chan struct{}, numGoroutines)

	// Launch all goroutines
	for range numGoroutines {
		wg.Go(func() {
			// Wait for signal to start simultaneously
			<-startBarrier

			done, err := p.Start(ctx)
			if err != nil {
				errors <- err
				return
			}
			<-done
			successes <- struct{}{}
		})
	}

	// Give goroutines time to reach the barrier
	time.Sleep(50 * time.Millisecond)

	// Release all goroutines simultaneously
	close(startBarrier)

	// Wait for all to complete
	wg.Wait()
	close(errors)
	close(successes)

	// Count results
	successCount := 0
	errorCount := 0
	for range successes {
		successCount++
	}
	for range errors {
		errorCount++
	}

	// Exactly one should succeed, rest should get "already running" error
	if successCount != 1 {
		t.Errorf("Success count = %d, want 1 (only one Start() should succeed)", successCount)
	}
	if errorCount != numGoroutines-1 {
		t.Errorf("Error count = %d, want %d", errorCount, numGoroutines-1)
	}
}

func TestProgram_ConcurrentStartShutdownRace(t *testing.T) {
	t.Parallel()

	p := New("race-start-shutdown", "sleep", Args("0.01"))
	ctx := t.Context()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = p.Shutdown(5 * time.Millisecond)
			}
		})
	}

	for range 100 {
		done, err := p.Start(ctx)
		if err == nil {
			<-done
		}
	}

	close(stop)
	wg.Wait()
}

func TestProgram_SubscribeLogsLargeBacklog(t *testing.T) {
	t.Parallel()

	p := New("large-backlog", "seq", Args("1500"))

	done, err := p.Start(t.Context())
	if err != nil {
		t.Fatalf("Start() unexpected error = %v", err)
	}
	<-done

	subCtx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ch := p.SubscribeLogs(subCtx, true)

	var lines []string
	timeout := time.After(2 * time.Second)
	for len(lines) < 1500 {
		select {
		case line := <-ch:
			lines = append(lines, line.Message)
		case <-timeout:
			t.Fatalf("timed out waiting for backlog: got %d lines, want 1500", len(lines))
		}
	}

	if lines[0] != "1" {
		t.Errorf("first backlog line = %q, want %q", lines[0], "1")
	}
	if lines[len(lines)-1] != "1500" {
		t.Errorf("last backlog line = %q, want %q", lines[len(lines)-1], "1500")
	}
}
