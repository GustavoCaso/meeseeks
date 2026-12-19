package server

import (
	"slices"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

type identityRecorder chan program.ProcessIdentity

func (r identityRecorder) ProcessStarted(id program.ProcessIdentity) { r <- id }
func (r identityRecorder) ProcessExited(program.ProcessIdentity)     {}

// TestServer_StartLeavesProcessesFromAnotherBoot covers a registry that
// survived a power loss while another process got the same PID and start tick.
func TestServer_StartLeavesProcessesFromAnotherBoot(t *testing.T) {
	dir := shortTempDir(t)
	s, runs := newRecordingServer(t, dir)

	recorder := make(identityRecorder, 1)
	unrelated := program.New("unrelated", "sleep",
		program.Args("30"), program.Async(), program.Tracker(recorder))
	done, err := unrelated.Start(t.Context())
	if err != nil {
		t.Fatalf("start unrelated process: %v", err)
	}
	t.Cleanup(func() { _ = unrelated.Shutdown(time.Second) })

	stale := <-recorder
	stale.BootID = "00000000-0000-0000-0000-000000000000"
	writeRegistry(t, s.processes.path, stale)

	if err = s.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v, a record from another boot must not block startup", err)
	}
	waitForServerRun(t, runs)

	select {
	case <-done:
		t.Fatal("a process from this boot was stopped for a record of another boot")
	case <-time.After(300 * time.Millisecond):
	}
	if slices.Contains(readRegistry(t, s.processes.path), stale) {
		t.Fatal("the record from another boot was kept")
	}
}
