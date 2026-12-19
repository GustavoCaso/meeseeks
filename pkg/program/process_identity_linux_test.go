package program

import (
	"errors"
	"testing"
	"time"
)

func TestIdentifyProcess_RecordsTheCurrentBoot(t *testing.T) {
	t.Parallel()

	want, err := currentBootID()
	if err != nil {
		t.Fatalf("currentBootID() error = %v", err)
	}

	id, _ := startGroupLeader(t, "sleep 30")
	if id.BootID != want {
		t.Fatalf("BootID = %q, want %q", id.BootID, want)
	}
}

func TestIdentifyProcess_FailsWhenBootIDIsUnreadable(t *testing.T) {
	t.Parallel()

	current, _ := startGroupLeader(t, "sleep 30")
	errUnreadable := errors.New("unreadable boot ID")

	_, err := identifyProcess(current.PID, time.Second, func() (string, error) {
		return "", errUnreadable
	})
	if !errors.Is(err, errUnreadable) {
		t.Fatalf("identifyProcess() error = %v, want %v", err, errUnreadable)
	}
}
