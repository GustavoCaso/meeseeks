package program

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// ProcessIdentity identifies one OS process. A PID alone is not enough, because
// the OS reuses PIDs. The start time distinguishes a program's process from an
// unrelated process that later received the same PID.
//
// On Linux the start time is counted from boot, so BootID names the boot it
// belongs to. It is empty on other systems, whose start times are absolute.
type ProcessIdentity struct {
	PID       int           `json:"pid"`
	StartTime uint64        `json:"start_time"`
	BootID    string        `json:"boot_id,omitempty"`
	KillGrace time.Duration `json:"kill_grace"`
}

// identifyProcess builds the identity of a running process. It fails if the
// identity would be incomplete, because an incomplete one cannot be verified
// after a crash.
func identifyProcess(
	pid int,
	grace time.Duration,
	bootID func() (string, error),
) (ProcessIdentity, error) {
	startTime, err := processStartTime(pid)
	if err != nil {
		return ProcessIdentity{}, err
	}
	boot, err := bootID()
	if err != nil {
		return ProcessIdentity{}, fmt.Errorf("read boot ID: %w", err)
	}
	return ProcessIdentity{PID: pid, StartTime: startTime, BootID: boot, KillGrace: grace}, nil
}

// ProcessTracker is told when a program's process starts and ends, so a
// supervisor can find processes it left behind if it crashes.
type ProcessTracker interface {
	ProcessStarted(ProcessIdentity)
	ProcessExited(ProcessIdentity)
}

// Tracker reports this program's processes to tracker.
func Tracker(tracker ProcessTracker) Option {
	return func(p *program) {
		p.tracker = tracker
	}
}

// ErrInvalidOrphan means a recorded identity can never name a program's
// process, so retrying it is pointless.
var ErrInvalidOrphan = errors.New("invalid orphan record")

// TerminateOrphan stops the process group of a program left behind by a crashed
// supervisor, escalating to a forced kill after id.KillGrace.
//
// The identity comes from a file on disk, so it is verified first. A process
// that has exited, or whose PID now belongs to something else, is left alone.
// So is a process recorded during another boot or, on Linux, without a boot ID.
// If the current boot cannot be determined, nothing is signaled and an error is
// returned, because the process may still be the recorded one.
//
// PIDs that would address other processes are refused, because signaling
// process group -1 reaches every process the user owns.
func TerminateOrphan(id ProcessIdentity) error {
	return terminateOrphan(id, currentBootID)
}

func terminateOrphan(id ProcessIdentity, bootID func() (string, error)) error {
	if id.PID <= 1 || id.PID == os.Getpid() {
		return fmt.Errorf("%w: refusing to terminate process %d", ErrInvalidOrphan, id.PID)
	}

	startTime, err := processStartTime(id.PID)
	if err != nil || startTime != id.StartTime {
		return nil //nolint:nilerr // A process that cannot be inspected has exited
	}

	boot, err := bootID()
	if err != nil {
		return fmt.Errorf("read boot ID: %w", err)
	}
	if boot != id.BootID {
		return nil
	}
	return terminateOrphanGroup(id)
}
