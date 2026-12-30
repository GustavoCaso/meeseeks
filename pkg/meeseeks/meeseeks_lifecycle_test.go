package meeseeks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

const (
	// reloadRaceInstances is how many managers run a reload race test. The
	// failures depend on goroutine scheduling, so one attempt can miss them.
	reloadRaceInstances = 24
	// testSchedulerTick replaces the one-second production tick so the reload
	// race tests can run many instances quickly.
	testSchedulerTick = 5 * time.Millisecond
	// testInterval is the schedule of programs in the reload race tests.
	testInterval = 20 * time.Millisecond
	// schedulerTickWait is long enough for a scheduler tick to become pending
	// while the program is still running.
	schedulerTickWait = 3 * testSchedulerTick
	// recordRunAndSleep appends to the file in $1, then stays running.
	recordRunAndSleep = `echo run >> "$1"; exec sleep 30`
)

func withSchedulerTick(tick time.Duration) Option {
	return func(m *meeseek) {
		m.schedulerTick = tick
	}
}

func recordingProgram(name, runsFile string, opts ...program.Option) program.Program {
	args := program.Args("-c", recordRunAndSleep, "sh", runsFile)
	return program.New(name, "sh", append([]program.Option{args}, opts...)...)
}

func countRuns(t *testing.T, runsFile string) int {
	t.Helper()

	data, err := os.ReadFile(runsFile)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatalf("read runs file: %v", err)
	}
	return strings.Count(string(data), "run\n")
}

func waitForRuns(t *testing.T, runsFile string, want int) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if countRuns(t, runsFile) >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("program ran %d times, want at least %d", countRuns(t, runsFile), want)
}

// waitForStatistic polls a program's statistics until done accepts them.
func waitForStatistic(t *testing.T, m Meeseek, name string, done func(Statistics) bool) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if stats, err := m.Statistic(name); err == nil && done(stats) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	stats, err := m.Statistic(name)
	t.Fatalf("statistics of %s never reached the expected state: %+v (error: %v)", name, stats, err)
}

func shutdownOnCleanup(t *testing.T, m Meeseek) {
	t.Helper()
	t.Cleanup(func() { _ = m.Shutdown(2 * time.Second) })
}

func TestMeeseekReload_RemovingRunningScheduledProgramKeepsManagerAlive(t *testing.T) {
	t.Parallel()

	for i := range reloadRaceInstances {
		t.Run(fmt.Sprintf("instance %d", i), func(t *testing.T) {
			t.Parallel()

			runs := filepath.Join(t.TempDir(), "runs")
			m := New(withSchedulerTick(testSchedulerTick))
			shutdownOnCleanup(t, m)
			removed := recordingProgram("removed", runs, program.Interval(testInterval))
			if err := m.AddProgram(removed); err != nil {
				t.Fatalf("AddProgram() error = %v", err)
			}

			ctx := t.Context()
			m.Start(ctx)
			waitForRuns(t, runs, 1)
			time.Sleep(schedulerTickWait)

			m.Reload(ctx, []program.Program{program.New("replacement", "true")}, time.Second)
			time.Sleep(50 * time.Millisecond)

			if _, err := m.Statistic("replacement"); err != nil {
				t.Fatalf("Statistic() after reload error = %v", err)
			}
		})
	}
}

func TestMeeseekReload_ChangedScheduledProgramKeepsItsSchedule(t *testing.T) {
	t.Parallel()

	for i := range reloadRaceInstances {
		t.Run(fmt.Sprintf("instance %d", i), func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			oldRuns := filepath.Join(dir, "old")
			newRuns := filepath.Join(dir, "new")
			m := New(withSchedulerTick(testSchedulerTick))
			shutdownOnCleanup(t, m)
			oldVersion := recordingProgram("job", oldRuns, program.Interval(testInterval))
			if err := m.AddProgram(oldVersion); err != nil {
				t.Fatalf("AddProgram() error = %v", err)
			}

			ctx := t.Context()
			m.Start(ctx)
			waitForRuns(t, oldRuns, 1)
			time.Sleep(schedulerTickWait)

			newVersion := program.New(
				"job",
				"sh",
				program.Args("-c", `echo run >> "$1"`, "sh", newRuns),
				program.Interval(testInterval),
			)
			m.Reload(ctx, []program.Program{newVersion}, time.Second)

			waitForRuns(t, newRuns, 2)
		})
	}
}

func TestMeeseek_StopEndsPendingRetries(t *testing.T) {
	t.Parallel()

	const failAfterRecording = `echo run >> "$1"; exit 1`

	tests := []struct {
		name    string
		script  string
		options []program.Option
		launch  func(context.Context, Meeseek) error
	}{
		{
			name:    "program launched by Start",
			script:  recordRunAndSleep,
			options: []program.Option{program.RetryCount(3)},
			launch: func(ctx context.Context, m Meeseek) error {
				m.Start(ctx)
				return nil
			},
		},
		{
			name:    "program launched by RunAsync",
			script:  recordRunAndSleep,
			options: []program.Option{program.RetryCount(3)},
			launch: func(_ context.Context, m Meeseek) error {
				return m.RunAsync("job")
			},
		},
		{
			name:   "program waiting for its retry delay",
			script: failAfterRecording,
			options: []program.Option{
				program.RetryCount(3),
				program.RetryDelay(400 * time.Millisecond),
			},
			launch: func(ctx context.Context, m Meeseek) error {
				m.Start(ctx)
				return nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runs := filepath.Join(t.TempDir(), "runs")
			m := New()
			shutdownOnCleanup(t, m)
			args := program.Args("-c", tt.script, "sh", runs)
			opts := append([]program.Option{args}, tt.options...)
			if err := m.AddProgram(program.New("job", "sh", opts...)); err != nil {
				t.Fatalf("AddProgram() error = %v", err)
			}

			ctx := t.Context()
			if err := tt.launch(ctx, m); err != nil {
				t.Fatalf("launch error = %v", err)
			}
			waitForRuns(t, runs, 1)

			if err := m.Stop("job", 2*time.Second); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			time.Sleep(800 * time.Millisecond)

			if got := countRuns(t, runs); got != 1 {
				t.Fatalf("program ran %d times after Stop, want 1", got)
			}
		})
	}
}

func TestMeeseek_ProgramInInitialDelayNeverRunsAfterBeingStopped(t *testing.T) {
	t.Parallel()

	const initialDelay = 400 * time.Millisecond

	tests := []struct {
		name string
		stop func(context.Context, Meeseek)
	}{
		{
			name: "Stop",
			stop: func(_ context.Context, m Meeseek) {
				if err := m.Stop("delayed", time.Second); err != nil {
					t.Errorf("Stop() error = %v", err)
				}
			},
		},
		{
			name: "Shutdown",
			stop: func(_ context.Context, m Meeseek) {
				if err := m.Shutdown(time.Second); err != nil {
					t.Errorf("Shutdown() error = %v", err)
				}
			},
		},
		{
			name: "Reload removing the program",
			stop: func(ctx context.Context, m Meeseek) {
				m.Reload(ctx, []program.Program{program.New("other", "true")}, time.Second)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runs := filepath.Join(t.TempDir(), "runs")
			m := New()
			shutdownOnCleanup(t, m)
			delayed := recordingProgram("delayed", runs, program.InitialDelay(initialDelay))
			if err := m.AddProgram(delayed); err != nil {
				t.Fatalf("AddProgram() error = %v", err)
			}

			ctx := t.Context()
			m.Start(ctx)
			tt.stop(ctx, m)
			time.Sleep(2 * initialDelay)

			if got := countRuns(t, runs); got != 0 {
				t.Fatalf("program ran %d times after being stopped, want 0", got)
			}
		})
	}
}

func TestMeeseek_StoppingDuringInitialDelayEndsTheLaunchWithoutFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		stop func(Meeseek) error
	}{
		{
			name: "Stop",
			stop: func(m Meeseek) error { return m.Stop("delayed", time.Second) },
		},
		{
			name: "Shutdown",
			stop: func(m Meeseek) error { return m.Shutdown(time.Second) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runs := filepath.Join(t.TempDir(), "runs")
			m := New()
			shutdownOnCleanup(t, m)
			delayed := recordingProgram("delayed", runs, program.InitialDelay(time.Hour))
			if err := m.AddProgram(delayed); err != nil {
				t.Fatalf("AddProgram() error = %v", err)
			}

			ctx := t.Context()
			m.Start(ctx)
			if err := tt.stop(m); err != nil {
				t.Fatalf("stop error = %v", err)
			}

			waitCtx, waitCancel := context.WithTimeout(ctx, 2*time.Second)
			defer waitCancel()
			if err := m.Wait(waitCtx); err != nil {
				t.Fatalf("Wait() after stopping delayed program: %v", err)
			}

			stats, err := m.Statistic("delayed")
			if err != nil {
				t.Fatalf("Statistic() error = %v", err)
			}
			if stats.Failed != 0 {
				t.Fatalf("Failed = %d, want 0 for a program that never ran", stats.Failed)
			}
		})
	}
}

func TestMeeseekReload_UnchangedProgramKeepsRunning(t *testing.T) {
	t.Parallel()

	runs := filepath.Join(t.TempDir(), "runs")
	m := New()
	shutdownOnCleanup(t, m)
	if err := m.AddProgram(recordingProgram("kept", runs)); err != nil {
		t.Fatalf("AddProgram() error = %v", err)
	}

	ctx := t.Context()
	m.Start(ctx)
	waitForRuns(t, runs, 1)

	m.Reload(ctx, []program.Program{recordingProgram("kept", runs)}, time.Second)
	time.Sleep(200 * time.Millisecond)

	if got := countRuns(t, runs); got != 1 {
		t.Fatalf("unchanged program started %d times, want 1", got)
	}
	stats, err := m.Statistic("kept")
	if err != nil {
		t.Fatalf("Statistic() error = %v", err)
	}
	if stats.State != program.StateToString[program.StateRunning] {
		t.Fatalf("State = %s, want running", stats.State)
	}
}

func TestMeeseekReload_OnlyChangedProgramRestarts(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keptRuns := filepath.Join(dir, "kept")
	oldRuns := filepath.Join(dir, "old")
	newRuns := filepath.Join(dir, "new")
	m := New()
	shutdownOnCleanup(t, m)
	for _, prog := range []program.Program{
		recordingProgram("kept", keptRuns),
		recordingProgram("changed", oldRuns),
	} {
		if err := m.AddProgram(prog); err != nil {
			t.Fatalf("AddProgram() error = %v", err)
		}
	}

	ctx := t.Context()
	m.Start(ctx)
	waitForRuns(t, keptRuns, 1)
	waitForRuns(t, oldRuns, 1)

	m.Reload(ctx, []program.Program{
		recordingProgram("kept", keptRuns),
		recordingProgram("changed", newRuns),
	}, time.Second)
	waitForRuns(t, newRuns, 1)
	time.Sleep(100 * time.Millisecond)

	if got := countRuns(t, keptRuns); got != 1 {
		t.Fatalf("unchanged program started %d times, want 1", got)
	}
	stats, err := m.Statistic("changed")
	if err != nil {
		t.Fatalf("Statistic() error = %v", err)
	}
	if stats.Failed != 0 {
		t.Fatalf("new version has Failed = %d from stopping its old version", stats.Failed)
	}
}

func TestMeeseekShutdown_StopsProgramsConcurrently(t *testing.T) {
	t.Parallel()

	const (
		programs    = 3
		stopTimeout = time.Second
	)
	// Each program ignores SIGTERM, so it only ends when SIGKILL follows the
	// stop timeout.
	const ignoreTerm = `trap "" TERM; echo run >> "$1"; while :; do sleep 0.05; done`

	runs := filepath.Join(t.TempDir(), "runs")
	m := New()
	for i := range programs {
		prog := program.New(
			fmt.Sprintf("stubborn-%d", i),
			"sh",
			program.Args("-c", ignoreTerm, "sh", runs),
		)
		if err := m.AddProgram(prog); err != nil {
			t.Fatalf("AddProgram() error = %v", err)
		}
	}

	m.Start(t.Context())
	waitForRuns(t, runs, programs)

	started := time.Now()
	_ = m.Shutdown(stopTimeout)
	elapsed := time.Since(started)

	// One after another would take programs*stopTimeout.
	if limit := 2 * stopTimeout; elapsed >= limit {
		t.Fatalf("Shutdown took %s for %d programs, want under %s", elapsed, programs, limit)
	}
}

func TestMeeseekWait_ConcurrentReloadRace(t *testing.T) {
	t.Parallel()

	m := New()
	shutdownOnCleanup(t, m)

	ctx := t.Context()
	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// Wait with nothing active must return immediately.
	if err := m.Wait(waitCtx); err != nil {
		t.Fatalf("Wait() with no active programs error = %v", err)
	}

	stopWaiters := make(chan struct{})
	waitErrs := make(chan error, 4)
	doneWaiters := make(chan struct{})

	// Multiple concurrent Wait callers repeatedly waiting while Reload launches
	// and replaces fast programs.
	const waiters = 4
	for range waiters {
		go func() {
			defer func() {
				doneWaiters <- struct{}{}
			}()
			for {
				select {
				case <-stopWaiters:
					return
				default:
				}
				if err := m.Wait(waitCtx); err != nil {
					waitErrs <- err
					return
				}
			}
		}()
	}

	for i := range 200 {
		prog := program.New(fmt.Sprintf("job-%d", i), "true")
		if err := m.Reload(ctx, []program.Program{prog}, time.Second); err != nil {
			t.Fatalf("Reload() %d error = %v", i, err)
		}
	}

	close(stopWaiters)
	for range waiters {
		<-doneWaiters
	}

	close(waitErrs)
	for err := range waitErrs {
		t.Fatalf("Wait() error = %v", err)
	}

	if err := m.Wait(waitCtx); err != nil {
		t.Fatalf("final Wait() error = %v", err)
	}
}

func TestMeeseekWait_ConcurrentRunAsyncRace(t *testing.T) {
	t.Parallel()

	m := New()
	shutdownOnCleanup(t, m)

	prog := program.New("quick", "true")
	if err := m.AddProgram(prog); err != nil {
		t.Fatalf("AddProgram() error = %v", err)
	}

	ctx := t.Context()
	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	stopWaiters := make(chan struct{})
	waitErrs := make(chan error, 4)
	doneWaiters := make(chan struct{})

	const waiters = 4
	for range waiters {
		go func() {
			defer func() {
				doneWaiters <- struct{}{}
			}()
			for {
				select {
				case <-stopWaiters:
					return
				default:
				}
				if err := m.Wait(waitCtx); err != nil {
					waitErrs <- err
					return
				}
			}
		}()
	}

	for range 100 {
		_ = m.RunAsync("quick")
		if err := m.Wait(waitCtx); err != nil {
			t.Fatalf("Wait() error = %v", err)
		}
	}

	close(stopWaiters)
	for range waiters {
		<-doneWaiters
	}

	close(waitErrs)
	for err := range waitErrs {
		t.Fatalf("Wait() error = %v", err)
	}
}

func TestMeeseekWait_MultipleWaitersAndConcurrentShutdown(t *testing.T) {
	t.Parallel()

	runs := filepath.Join(t.TempDir(), "runs")
	m := New()
	if err := m.AddProgram(recordingProgram("sleeper", runs)); err != nil {
		t.Fatalf("AddProgram() error = %v", err)
	}

	m.Start(t.Context())
	waitForRuns(t, runs, 1)

	// Multiple concurrent Wait callers must all unblock when Shutdown completes.
	const callers = 3
	waitDone := make(chan error, callers)
	for range callers {
		go func() {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			waitDone <- m.Wait(ctx)
		}()
	}

	shutdownDone := make(chan error, 2)
	for range 2 {
		go func() {
			shutdownDone <- m.Shutdown(2 * time.Second)
		}()
	}

	for range 2 {
		if err := <-shutdownDone; err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
	}
	for range callers {
		if err := <-waitDone; err != nil {
			t.Fatalf("Wait() error = %v", err)
		}
	}
}

// heldRun is a program whose run ends only when released, even after a stop.
type heldRun struct {
	program.Program

	started chan struct{}
	release chan struct{}
}

func (p *heldRun) Run(context.Context) (program.RunResult, error) {
	close(p.started)
	<-p.release
	return program.RunResult{State: program.StateCancelled}, nil
}

func TestMeeseekReload_StoppedRunDoesNotScheduleItsReplacement(t *testing.T) {
	t.Parallel()

	old := &heldRun{
		Program: program.New("job", "echo"),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	m := New().(*meeseek)
	if err := m.AddProgram(old); err != nil {
		t.Fatalf("AddProgram() error = %v", err)
	}
	t.Cleanup(func() { _ = m.Shutdown(time.Second) })
	m.Start(t.Context())
	<-old.started

	if err := m.Stop("job", time.Second); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	// The replacement waits out its initial delay, so it has not run either.
	replacement := program.New("job", "echo",
		program.Interval(time.Hour), program.InitialDelay(time.Hour))
	if err := m.Reload(t.Context(), []program.Program{replacement}, time.Second); err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	close(old.release)

	// Only the replacement's launch is left once the old one has ended.
	deadline := time.Now().Add(10 * time.Second)
	for {
		m.mu.RLock()
		active := m.active
		m.mu.RUnlock()
		if active == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d launches active, want 1", active)
		}
		time.Sleep(time.Millisecond)
	}

	if lastRunAt, _ := m.lastRunAt("job"); !lastRunAt.IsZero() {
		t.Fatalf("the replaced run set the replacement's last run to %s", lastRunAt)
	}
}
