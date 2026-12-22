package program

import (
	"context"
	"errors"
	"testing"
	"time"
)

// runInBackground runs prog and delivers the result of that run.
func runInBackground(ctx context.Context, prog Program) <-chan RunResult {
	results := make(chan RunResult, 1)
	go func() {
		result, _ := prog.Run(ctx)
		results <- result
	}()
	return results
}

// waitForLine returns once prog has written a line, so its script is running.
func waitForLine(t *testing.T, prog Program) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for prog.Stdout() == "" {
		if time.Now().After(deadline) {
			t.Fatal("program never wrote a line")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func awaitResult(t *testing.T, results <-chan RunResult) RunResult {
	t.Helper()

	select {
	case result := <-results:
		return result
	case <-time.After(20 * time.Second):
		t.Fatal("run never ended")
		return RunResult{}
	}
}

func TestProgram_Run_ReportsHowTheRunEnded(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		script   string
		state    ProcessState
		exitCode int
	}{
		{name: "success", script: "exit 0", state: StateFinished, exitCode: 0},
		{name: "failure", script: "exit 3", state: StateError, exitCode: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			before := time.Now().Round(0)
			result, err := New("job", "sh", Args("-c", tt.script)).Run(t.Context())
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if result.State != tt.state || result.Interrupted {
				t.Fatalf("result = %+v, want state %s and not interrupted",
					result, StateToString[tt.state])
			}
			if result.Exit == nil || result.Exit.ExitCode != tt.exitCode {
				t.Fatalf("Exit = %+v, want exit code %d", result.Exit, tt.exitCode)
			}
			if result.StartedAt.Before(before) || result.Duration <= 0 {
				t.Fatalf("run started at %s for %s, want it after %s",
					result.StartedAt, result.Duration, before)
			}
		})
	}
}

func TestProgram_Run_ReportsAFailedLaunch(t *testing.T) {
	t.Parallel()

	result, err := New("missing", "meeseeks-command-that-does-not-exist").Run(t.Context())
	if err == nil {
		t.Fatal("Run() succeeded for a missing command")
	}
	if result.State != StateError || result.Exit != nil || result.Interrupted ||
		result.StartedAt.IsZero() {
		t.Fatalf("result = %+v, want an error without a process", result)
	}
}

func TestProgram_Run_RefusesARunningProgram(t *testing.T) {
	t.Parallel()

	prog := New("job", "sh", Async(), Args("-c", "echo ready; exec sleep 30"))
	t.Cleanup(func() { _ = prog.Shutdown(time.Second) })
	results := runInBackground(t.Context(), prog)
	waitForLine(t, prog)

	if _, err := prog.Run(t.Context()); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second Run() error = %v, want %v", err, ErrAlreadyRunning)
	}
	if err := prog.Shutdown(5 * time.Second); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	awaitResult(t, results)
}

func TestProgram_Run_OnlyAStopInterrupts(t *testing.T) {
	t.Parallel()

	const script = "echo ready; exec sleep 30"

	t.Run("shutdown", func(t *testing.T) {
		t.Parallel()
		prog := New("job", "sh", Args("-c", script))
		results := runInBackground(t.Context(), prog)
		waitForLine(t, prog)
		if err := prog.Shutdown(5 * time.Second); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		if result := awaitResult(t, results); !result.Interrupted {
			t.Fatalf("result = %+v, want it interrupted", result)
		}
	})

	t.Run("cancelled context", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		prog := New("job", "sh", Args("-c", script), Deadline(time.Hour))
		results := runInBackground(ctx, prog)
		waitForLine(t, prog)
		cancel()
		if result := awaitResult(t, results); !result.Interrupted {
			t.Fatalf("result = %+v, want it interrupted", result)
		}
	})

	t.Run("missed deadline", func(t *testing.T) {
		t.Parallel()
		prog := New("job", "sleep", Args("30"), Deadline(300*time.Millisecond))
		result := awaitResult(t, runInBackground(t.Context(), prog))
		if result.Interrupted || result.State == StateFinished {
			t.Fatalf("result = %+v, want a failure that is not interrupted", result)
		}
	})
}
