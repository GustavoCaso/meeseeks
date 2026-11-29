//go:build !windows

package program

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// startGroupLeader runs a script as the leader of a new process group, the way
// programs run, and reaps it so an exit is observable. The script's stdin stays
// open until the identity is read, so a script that should exit must wait for
// EOF first. Otherwise it could be reaped before its start time is known.
func startGroupLeader(t *testing.T, script string) (ProcessIdentity, <-chan struct{}) {
	t.Helper()

	// Not tied to a context, because the code under test must stop it.
	cmd := exec.Command("sh", "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("open stdin: %v", err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatalf("start process: %v", err)
	}

	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-exited
	})

	startTime, err := processStartTime(cmd.Process.Pid)
	if err != nil {
		t.Fatalf("processStartTime() error = %v", err)
	}
	_ = stdin.Close()
	return ProcessIdentity{
		PID:       cmd.Process.Pid,
		StartTime: startTime,
		KillGrace: time.Second,
	}, exited
}

func waitForExit(t *testing.T, exited <-chan struct{}) {
	t.Helper()

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("process still running")
	}
}

func groupIsGone(pgid int) bool {
	return errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
}

func TestTerminateOrphan_StopsTheWholeProcessGroup(t *testing.T) {
	t.Parallel()

	id, exited := startGroupLeader(t, "sleep 30 & wait")

	if err := TerminateOrphan(id); err != nil {
		t.Fatalf("TerminateOrphan() error = %v", err)
	}

	waitForExit(t, exited)
	deadline := time.Now().Add(2 * time.Second)
	for !groupIsGone(id.PID) {
		if time.Now().After(deadline) {
			t.Fatal("a descendant survived")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTerminateOrphan_KillsProcessThatIgnoresSIGTERM(t *testing.T) {
	t.Parallel()

	id, exited := startGroupLeader(t, `trap "" TERM; while :; do sleep 1; done`)
	id.KillGrace = 200 * time.Millisecond
	// Give the shell time to install its trap.
	time.Sleep(100 * time.Millisecond)

	if err := TerminateOrphan(id); err != nil {
		t.Fatalf("TerminateOrphan() error = %v", err)
	}

	waitForExit(t, exited)
}

func TestTerminateOrphan_LeavesProcessThatReusedThePID(t *testing.T) {
	t.Parallel()

	id, exited := startGroupLeader(t, "sleep 30")
	id.StartTime++

	if err := TerminateOrphan(id); err != nil {
		t.Fatalf("TerminateOrphan() error = %v", err)
	}

	select {
	case <-exited:
		t.Fatal("an unrelated process with a reused PID was stopped")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestTerminateOrphan_RefusesPIDsThatWouldSignalOtherProcesses(t *testing.T) {
	t.Parallel()

	for _, pid := range []int{-1, 0, 1, os.Getpid()} {
		startTime, _ := processStartTime(pid)
		err := TerminateOrphan(ProcessIdentity{PID: pid, StartTime: startTime})
		if err == nil {
			t.Fatalf("TerminateOrphan(pid=%d) succeeded, want refusal", pid)
		}
	}
}

func TestTerminateOrphan_IgnoresProcessAlreadyGone(t *testing.T) {
	t.Parallel()

	id, exited := startGroupLeader(t, "read _")
	waitForExit(t, exited)

	if err := TerminateOrphan(id); err != nil {
		t.Fatalf("TerminateOrphan() error = %v", err)
	}
}

// TestTerminateOrphan_GroupOfZombiesCountsAsStopped covers a parent that does
// not reap promptly. On Linux, signaling a group of only zombies succeeds, so
// the group looks alive although nothing in it can run.
func TestTerminateOrphan_GroupOfZombiesCountsAsStopped(t *testing.T) {
	t.Parallel()

	// The test process is the parent and does not reap until cleanup, so the
	// leader stays a zombie after it is killed.
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start process: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	startTime, err := processStartTime(cmd.Process.Pid)
	if err != nil {
		t.Fatalf("processStartTime() error = %v", err)
	}
	const grace = 3 * time.Second
	id := ProcessIdentity{PID: cmd.Process.Pid, StartTime: startTime, KillGrace: grace}

	started := time.Now()
	if err = TerminateOrphan(id); err != nil {
		t.Fatalf("TerminateOrphan() error = %v, a group of zombies has stopped", err)
	}
	if elapsed := time.Since(started); elapsed >= grace {
		t.Fatalf("TerminateOrphan() took %s, waiting out the kill grace for zombies", elapsed)
	}
}
