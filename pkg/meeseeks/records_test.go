package meeseeks

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/storage"
	"github.com/GustavoCaso/meeseeks/pkg/storage/memory"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// storedRecords returns every record of a program.
func storedRecords(t *testing.T, store storage.Storage, name string) []storage.RunRecord {
	t.Helper()

	records, err := store.RecordsSince(t.Context(), name, time.Time{})
	if err != nil {
		t.Fatalf("RecordsSince() error = %v", err)
	}
	return records
}

func addProgram(t *testing.T, m Meeseek, prog program.Program) {
	t.Helper()
	if err := m.AddProgram(prog); err != nil {
		t.Fatalf("AddProgram() error = %v", err)
	}
}

func statistic(t *testing.T, m Meeseek, name string) Statistics {
	t.Helper()
	stats, err := m.Statistic(name)
	if err != nil {
		t.Fatalf("Statistic() error = %v", err)
	}
	return stats
}

// runToCompletion starts a manager with one program and waits for its runs.
func runToCompletion(t *testing.T, store storage.Storage, prog program.Program) Meeseek {
	t.Helper()

	m := New(WithStorage(store))
	shutdownOnCleanup(t, m)
	addProgram(t, m, prog)
	m.Start(t.Context())

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := m.Wait(ctx); err != nil {
		t.Fatalf("Wait() error = %v", err)
	}
	return m
}

func requireCounts(t *testing.T, stats Statistics, successful, failed, retries int) {
	t.Helper()
	if stats.Successful != successful || stats.Failed != failed || stats.Retries != retries {
		t.Fatalf("got %d successful, %d failed and %d retries, want %d, %d and %d",
			stats.Successful, stats.Failed, stats.Retries, successful, failed, retries)
	}
}

func TestMeeseek_RecordsEveryRun(t *testing.T) {
	t.Parallel()

	// Fails until the file has three lines.
	const thirdTimeLucky = `echo run >> "$1"; [ "$(wc -l < "$1")" -ge 3 ]`

	runs := filepath.Join(t.TempDir(), "runs")
	store := memory.New(storage.Limits{})
	m := runToCompletion(t, store, program.New(
		"job", "sh", program.Args("-c", thirdTimeLucky, "sh", runs), program.RetryCount(5)))

	records := storedRecords(t, store, "job")
	if len(records) != 3 {
		t.Fatalf("got %d records, want 3: %+v", len(records), records)
	}
	for i, record := range records {
		wantState, wantExit := program.StateError, 1
		if i == 2 {
			wantState, wantExit = program.StateFinished, 0
		}
		if record.Retry != i || record.State != wantState || record.Interrupted ||
			record.ExitCode == nil || *record.ExitCode != wantExit || record.Duration <= 0 {
			t.Errorf("record %d = %+v, want state %s and exit code %d",
				i, record, program.StateToString[wantState], wantExit)
		}
	}
	requireCounts(t, statistic(t, m, "job"), 1, 2, 2)
}

func TestMeeseek_RecordsALaunchThatFailedToStart(t *testing.T) {
	t.Parallel()

	store := memory.New(storage.Limits{})
	m := runToCompletion(t, store, program.New("job", "meeseeks-command-that-does-not-exist"))

	records := storedRecords(t, store, "job")
	if len(records) != 1 || records[0].State != program.StateError || records[0].ExitCode != nil {
		t.Fatalf("records = %+v, want one error without an exit code", records)
	}
	stats := statistic(t, m, "job")
	requireCounts(t, stats, 0, 1, 0)
	if stats.Metrics.LastExit != nil {
		t.Fatalf("LastExit = %+v for a launch without a process", stats.Metrics.LastExit)
	}
}

func TestMeeseek_InterruptedRunsAreNeitherSuccessNorFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		stop func(t *testing.T, m Meeseek, runs string)
	}{
		{
			name: "Stop",
			stop: func(t *testing.T, m Meeseek, _ string) {
				if err := m.Stop("job", 5*time.Second); err != nil {
					t.Fatalf("Stop() error = %v", err)
				}
			},
		},
		{
			name: "Reload with a changed program",
			stop: func(t *testing.T, m Meeseek, runs string) {
				changed := recordingProgram("job", runs, program.InitialDelay(time.Hour))
				m.Reload(t.Context(), []program.Program{changed}, 5*time.Second)
			},
		},
		{
			name: "Shutdown",
			stop: func(t *testing.T, m Meeseek, _ string) {
				if err := m.Shutdown(5 * time.Second); err != nil {
					t.Fatalf("Shutdown() error = %v", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runs := filepath.Join(t.TempDir(), "runs")
			store := memory.New(storage.Limits{})
			m := New(WithStorage(store))
			shutdownOnCleanup(t, m)
			addProgram(t, m, recordingProgram("job", runs, program.RetryCount(3)))
			m.Start(t.Context())
			waitForRuns(t, runs, 1)

			tt.stop(t, m, runs)
			// Also waits for the record to reach the storage.
			if err := m.Shutdown(5 * time.Second); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			records := storedRecords(t, store, "job")
			if len(records) != 1 || !records[0].Interrupted {
				t.Fatalf("records = %+v, want one interrupted run", records)
			}
			stats := statistic(t, m, "job")
			requireCounts(t, stats, 0, 0, 0)
			if stats.Metrics.LastExit == nil {
				t.Fatal("LastExit = nil, want the interrupted run")
			}
		})
	}
}

func TestMeeseek_MissedDeadlineIsAFailure(t *testing.T) {
	t.Parallel()

	m := runToCompletion(t, memory.New(storage.Limits{}), program.New(
		"job", "sleep", program.Args("30"), program.Deadline(300*time.Millisecond)))
	requireCounts(t, statistic(t, m, "job"), 0, 1, 0)
}

func TestMeeseek_StatisticsSurviveARestart(t *testing.T) {
	t.Parallel()

	store := memory.New(storage.Limits{})
	first := runToCompletion(t, store, program.New("job", "sh", program.Args("-c", "exit 4")))
	before := statistic(t, first, "job")

	// The delay keeps the program from running again, and its definition differs.
	second := New(WithStorage(store))
	shutdownOnCleanup(t, second)
	addProgram(t, second, program.New(
		"job", "sh", program.Args("-c", "exit 4"),
		program.InitialDelay(time.Hour), program.Interval(time.Minute)))
	second.Start(t.Context())

	after := statistic(t, second, "job")
	requireCounts(t, after, 0, 1, 0)
	if after.Metrics.LastExit == nil || after.Metrics.LastExit.ExitCode != 4 ||
		after.Metrics.LastExit.Duration != before.Metrics.LastExit.Duration {
		t.Fatalf("LastExit = %+v, want %+v", after.Metrics.LastExit, before.Metrics.LastExit)
	}
	if after.State != program.StateToString[program.StateNotStarted] {
		t.Fatalf("State = %s, want not started", after.State)
	}
	if after.LastRunAt == "" {
		t.Fatal("LastRunAt is unset although the program ran before")
	}
	if after.NextRunAt != "" {
		t.Fatalf("NextRunAt = %s, want it empty before the first run", after.NextRunAt)
	}
}

func TestMeeseek_LastRunAtIsEmptyUntilARunEnds(t *testing.T) {
	t.Parallel()

	m := New()
	shutdownOnCleanup(t, m)
	addProgram(t, m, program.New("job", "echo"))
	if got := statistic(t, m, "job").LastRunAt; got != "" {
		t.Fatalf("LastRunAt = %q before the first run, want it empty", got)
	}
	if err := m.Run("job"); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got := statistic(t, m, "job").LastRunAt; got == "" {
		t.Fatal("LastRunAt is empty after a run")
	}
}

func TestMeeseek_StorageDoesNotDriveTheSchedule(t *testing.T) {
	t.Parallel()

	store := memory.New(storage.Limits{})
	exitCode := 0
	if err := store.Store(t.Context(), storage.RunRecord{
		ProgramName: "job",
		StartedAt:   time.Now(),
		State:       program.StateFinished,
		ExitCode:    &exitCode,
	}); err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	runs := filepath.Join(t.TempDir(), "runs")
	m := New(WithStorage(store))
	shutdownOnCleanup(t, m)
	addProgram(t, m, recordingProgram("job", runs, program.Interval(time.Hour)))
	m.Start(t.Context())
	waitForRuns(t, runs, 1)
}

func TestMeeseekReload_RemovedProgramGetsItsHistoryBack(t *testing.T) {
	t.Parallel()

	m := runToCompletion(t, memory.New(storage.Limits{}), program.New("job", "echo"))

	m.Reload(t.Context(), []program.Program{program.New("other", "echo")}, time.Second)
	if _, shown := m.Statistics()["job"]; shown {
		t.Fatal("a removed program is still shown")
	}

	back := program.New("job", "echo", program.InitialDelay(time.Hour))
	m.Reload(t.Context(), []program.Program{back}, time.Second)
	requireCounts(t, statistic(t, m, "job"), 1, 0, 0)
}

// testStorage fails every call with err, or blocks every call until release
// closes or its context ends.
type testStorage struct {
	err     error
	release chan struct{}
}

func (s *testStorage) call(ctx context.Context) error {
	if s.release != nil {
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.err
}

func (s *testStorage) Store(ctx context.Context, _ storage.RunRecord) error { return s.call(ctx) }

func (s *testStorage) RecordsSince(
	ctx context.Context,
	_ string,
	_ time.Time,
) ([]storage.RunRecord, error) {
	return nil, s.call(ctx)
}

func (s *testStorage) Summary(ctx context.Context, _ string) (storage.Summary, error) {
	return storage.Summary{}, s.call(ctx)
}

// warnings is a logger that keeps the warnings it gets.
type warnings struct {
	mu       sync.Mutex
	messages []string
}

func (*warnings) Debug(string, ...any) {}
func (*warnings) Info(string, ...any)  {}
func (*warnings) Error(string, ...any) {}
func (*warnings) Fatal(string, ...any) {}

func (w *warnings) Warn(msg string, _ ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.messages = append(w.messages, msg)
}

func (w *warnings) contains(msg string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Contains(w.messages, msg)
}

func TestMeeseek_FailingStorageLosesOnlyTheRecord(t *testing.T) {
	t.Parallel()

	logged := &warnings{}
	runs := filepath.Join(t.TempDir(), "runs")
	m := New(
		Logger(logged),
		WithStorage(&testStorage{err: errors.New("disk full")}),
		withSchedulerTick(testSchedulerTick),
	)
	shutdownOnCleanup(t, m)
	addProgram(t, m, program.New("job", "sh",
		program.Args("-c", `echo run >> "$1"`, "sh", runs), program.Interval(testInterval)))
	m.Start(t.Context())
	waitForRuns(t, runs, 3)

	waitForStatistic(t, m, "job", func(s Statistics) bool { return s.Successful >= 3 })
	if err := m.Shutdown(5 * time.Second); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if !logged.contains("run record lost") {
		t.Fatal("a failed write was not logged")
	}
}

func TestMeeseek_HungStorageDelaysOnlyUntilItsTimeout(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	defer close(release)

	logged := &warnings{}
	m := New(Logger(logged), WithStorage(&testStorage{release: release}))
	manager, ok := m.(*meeseek)
	if !ok {
		t.Fatalf("New() = %T, want *meeseek", m)
	}
	manager.storageTimeout = 50 * time.Millisecond

	// Reading the stored summary times out, so the program starts from zero.
	addProgram(t, m, program.New("quick", "echo", program.InitialDelay(time.Hour)))
	m.Start(t.Context())

	finished := make(chan error, 1)
	go func() {
		var err error
		for range 4 {
			err = errors.Join(err, m.Run("quick"))
		}
		finished <- errors.Join(err, m.Shutdown(5*time.Second))
	}()

	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("managing programs failed: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a hung storage held up the program past its timeout")
	}

	requireCounts(t, statistic(t, m, "quick"), 4, 0, 0)
	for _, want := range []string{"could not read earlier runs of program", "run record lost"} {
		if !logged.contains(want) {
			t.Errorf("the hung storage was not logged as %q", want)
		}
	}
}

func TestMeeseek_DefaultStorageKeepsStatistics(t *testing.T) {
	t.Parallel()

	m := New()
	shutdownOnCleanup(t, m)
	addProgram(t, m, program.New("job", "echo"))

	for range 2 {
		if err := m.Run("job"); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	}

	stats := statistic(t, m, "job")
	requireCounts(t, stats, 2, 0, 0)
	if stats.Metrics.LastExit == nil {
		t.Fatal("last exit is missing")
	}
}
