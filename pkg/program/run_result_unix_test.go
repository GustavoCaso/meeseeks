//go:build !windows

package program

import (
	"strings"
	"testing"
	"time"
)

// Windows has no signal a script could trap, so these cases are Unix only.
func TestProgram_Run_StopWithATrap(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		exit        string
		state       ProcessState
		interrupted bool
	}{
		{name: "clean exit is a success", exit: "exit 0", state: StateFinished},
		{name: "failed exit is interrupted", exit: "exit 1", state: StateError, interrupted: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			script := `trap "` + tt.exit + `" TERM; echo ready; while :; do sleep 0.05; done`
			prog := New("job", "sh", Args("-c", script))
			results := runInBackground(t.Context(), prog)
			waitForLine(t, prog)
			if err := prog.Shutdown(5 * time.Second); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			result := awaitResult(t, results)
			if result.State != tt.state || result.Interrupted != tt.interrupted {
				t.Fatalf("result = %+v, want state %s and interrupted %t",
					result, StateToString[tt.state], tt.interrupted)
			}
		})
	}
}

func TestProgram_Run_StopAfterAMissedDeadlineIsStillAFailure(t *testing.T) {
	t.Parallel()

	// The trap keeps the run going after its deadline, so the stop arrives
	// while it is already being terminated.
	script := `trap "echo late; sleep 0.5; exit 1" TERM; echo ready; while :; do sleep 0.05; done`
	prog := New("job", "sh", Args("-c", script), Deadline(500*time.Millisecond))
	results := runInBackground(t.Context(), prog)

	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(prog.Stdout(), "late") {
		if time.Now().After(deadline) {
			t.Fatal("deadline never reached the trap")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := prog.Shutdown(5 * time.Second); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}

	if result := awaitResult(t, results); result.Interrupted {
		t.Fatalf("result = %+v, want a missed deadline to stay a failure", result)
	}
}
