package program

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

func assertStillRunning(t *testing.T, exited <-chan struct{}) {
	t.Helper()

	select {
	case <-exited:
		t.Fatal("a process that could not be verified was stopped")
	case <-time.After(300 * time.Millisecond):
	}
}

// TestTerminateOrphan_LeavesProcessFromAnotherBoot covers a process that got
// the same PID and start tick after a reboot as a program had before it.
func TestTerminateOrphan_LeavesProcessFromAnotherBoot(t *testing.T) {
	t.Parallel()

	id, exited := startGroupLeader(t, "sleep 30")
	id.BootID = "00000000-0000-0000-0000-000000000000"

	if err := TerminateOrphan(id); err != nil {
		t.Fatalf("TerminateOrphan() error = %v", err)
	}
	assertStillRunning(t, exited)
}

// TestTerminateOrphan_LeavesProcessRecordedWithoutABootID covers a registry
// written before boot IDs were recorded.
func TestTerminateOrphan_LeavesProcessRecordedWithoutABootID(t *testing.T) {
	t.Parallel()

	current, exited := startGroupLeader(t, "sleep 30")
	record := fmt.Sprintf(
		`{"pid":%d,"start_time":%d,"kill_grace":1000000000}`,
		current.PID,
		current.StartTime,
	)
	var id ProcessIdentity
	if err := json.Unmarshal([]byte(record), &id); err != nil {
		t.Fatalf("decode record: %v", err)
	}

	if err := TerminateOrphan(id); err != nil {
		t.Fatalf("TerminateOrphan() error = %v", err)
	}
	assertStillRunning(t, exited)
}

func TestTerminateOrphan_FailsWithoutSignalingWhenBootIDIsUnreadable(t *testing.T) {
	t.Parallel()

	id, exited := startGroupLeader(t, "sleep 30")
	errUnreadable := errors.New("unreadable boot ID")
	unreadable := func() (string, error) { return "", errUnreadable }

	if err := terminateOrphan(id, unreadable); !errors.Is(err, errUnreadable) {
		t.Fatalf("terminateOrphan() error = %v, want %v", err, errUnreadable)
	}
	assertStillRunning(t, exited)

	// A record that names no running process needs no boot ID, so it must not
	// keep the daemon from starting.
	id.StartTime++
	if err := terminateOrphan(id, unreadable); err != nil {
		t.Fatalf("terminateOrphan() error = %v for a reused PID", err)
	}
	assertStillRunning(t, exited)
}
