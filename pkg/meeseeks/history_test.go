package meeseeks

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// storedRecords returns every record of a program.
func storedRecords(t *testing.T, storage Storage, name string) []RunRecord {
	t.Helper()

	records, err := storage.Records(t.Context(), name, time.Time{})
	if err != nil {
		t.Fatalf("Records() error = %v", err)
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
func runToCompletion(t *testing.T, storage Storage, prog program.Program) Meeseek {
	t.Helper()

	m := New(WithStorage(storage))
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
	storage := NewMemoryStorage(Limits{})
	m := runToCompletion(t, storage, program.New(
		"job", "sh", program.Args("-c", thirdTimeLucky, "sh", runs), program.RetryCount(5)))

	records := storedRecords(t, storage, "job")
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

	storage := NewMemoryStorage(Limits{})
	m := runToCompletion(t, storage, program.New("job", "meeseeks-command-that-does-not-exist"))

	records := storedRecords(t, storage, "job")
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
			storage := NewMemoryStorage(Limits{})
			m := New(WithStorage(storage))
			shutdownOnCleanup(t, m)
			addProgram(t, m, recordingProgram("job", runs, program.RetryCount(3)))
			m.Start(t.Context())
			waitForRuns(t, runs, 1)

			tt.stop(t, m, runs)
			// Also waits for the record to reach the storage.
			if err := m.Shutdown(5 * time.Second); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			records := storedRecords(t, storage, "job")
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

	m := runToCompletion(t, NewMemoryStorage(Limits{}), program.New(
		"job", "sleep", program.Args("30"), program.Deadline(300*time.Millisecond)))
	requireCounts(t, statistic(t, m, "job"), 0, 1, 0)
}

func TestMeeseek_StatisticsSurviveARestart(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage(Limits{})
	first := runToCompletion(t, storage, program.New("job", "sh", program.Args("-c", "exit 4")))
	before := statistic(t, first, "job")

	// The delay keeps the program from running again, and its definition differs.
	second := New(WithStorage(storage))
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
	if after.LastRunAt == (time.Time{}).Format(time.DateTime) {
		t.Fatal("LastRunAt is unset although the program ran before")
	}
	if after.NextRunAt != "" {
		t.Fatalf("NextRunAt = %s, want it empty before the first run", after.NextRunAt)
	}
}

func TestMeeseek_StorageDoesNotDriveTheSchedule(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage(Limits{})
	exitCode := 0
	if err := storage.Record(t.Context(), RunRecord{
		ProgramName: "job",
		StartedAt:   time.Now(),
		State:       program.StateFinished,
		ExitCode:    &exitCode,
	}); err != nil {
		t.Fatalf("Record() error = %v", err)
	}

	runs := filepath.Join(t.TempDir(), "runs")
	m := New(WithStorage(storage))
	shutdownOnCleanup(t, m)
	addProgram(t, m, recordingProgram("job", runs, program.Interval(time.Hour)))
	m.Start(t.Context())
	waitForRuns(t, runs, 1)
}

func TestMeeseekReload_RemovedProgramGetsItsHistoryBack(t *testing.T) {
	t.Parallel()

	m := runToCompletion(t, NewMemoryStorage(Limits{}), program.New("job", "echo"))

	m.Reload(t.Context(), []program.Program{program.New("other", "echo")}, time.Second)
	if _, shown := m.Statistics()["job"]; shown {
		t.Fatal("a removed program is still shown")
	}

	back := program.New("job", "echo", program.InitialDelay(time.Hour))
	m.Reload(t.Context(), []program.Program{back}, time.Second)
	requireCounts(t, statistic(t, m, "job"), 1, 0, 0)
}

// testStorage fails every call with err, or blocks every call until release
// closes. It ignores contexts, as a careless implementation might.
type testStorage struct {
	err     error
	release chan struct{}
}

func (s *testStorage) call() error {
	if s.release != nil {
		<-s.release
	}
	return s.err
}

func (s *testStorage) Record(context.Context, RunRecord) error { return s.call() }

func (s *testStorage) Records(context.Context, string, time.Time) ([]RunRecord, error) {
	return nil, s.call()
}

func (s *testStorage) Summary(context.Context, string) (Summary, error) {
	return Summary{}, s.call()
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

func (w *warnings) count(msg string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, m := range w.messages {
		if m == msg {
			n++
		}
	}
	return n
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

func TestMeeseek_BlockedStorageDoesNotHoldUpPrograms(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	defer close(release)

	logged := &warnings{}
	runs := filepath.Join(t.TempDir(), "runs")
	m := New(Logger(logged), WithStorage(&testStorage{release: release}))
	manager, ok := m.(*meeseek)
	if !ok {
		t.Fatalf("New() = %T, want *meeseek", m)
	}
	manager.history.loadTimeout = 50 * time.Millisecond
	manager.history.flushTimeout = 50 * time.Millisecond
	manager.history.maxPending = 2

	addProgram(t, m, recordingProgram("long", runs))
	addProgram(t, m, program.New("quick", "echo", program.InitialDelay(time.Hour)))

	finished := make(chan error, 1)
	go func() {
		m.Start(t.Context())
		err := m.Run("quick")
		for range 3 {
			err = errors.Join(err, m.Run("quick"))
		}
		err = errors.Join(err, m.Stop("long", 5*time.Second), m.Shutdown(5*time.Second))
		finished <- err
	}()

	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("managing programs failed: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a blocked storage held up the programs")
	}

	requireCounts(t, statistic(t, m, "quick"), 4, 0, 0)
	if !logged.contains("run record lost") {
		t.Fatal("a record that did not fit in the queue was not logged")
	}
}

// gateStorage blocks every call until release closes, and tells started when a
// call begins. It counts the calls that reach it.
type gateStorage struct {
	*MemoryStorage

	started chan struct{}
	release chan struct{}

	mu      sync.Mutex
	records int
}

func newGateStorage() *gateStorage {
	return &gateStorage{
		MemoryStorage: NewMemoryStorage(Limits{}),
		started:       make(chan struct{}, 1),
		release:       make(chan struct{}),
	}
}

func (s *gateStorage) wait() {
	select {
	case s.started <- struct{}{}:
	default:
	}
	<-s.release
}

func (s *gateStorage) Record(ctx context.Context, record RunRecord) error {
	s.wait()
	s.mu.Lock()
	s.records++
	s.mu.Unlock()
	return s.MemoryStorage.Record(ctx, record)
}

func (s *gateStorage) Summary(ctx context.Context, name string) (Summary, error) {
	s.wait()
	return s.MemoryStorage.Summary(ctx, name)
}

func (s *gateStorage) recordCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.records
}

// waitUntilIdle waits until the history has no storage call left to make.
func waitUntilIdle(t *testing.T, h *history) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for {
		h.mu.Lock()
		idle := h.idle == nil
		h.mu.Unlock()
		if idle {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the history never made its last storage call")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func finishedRecord(name string) RunRecord {
	exitCode := 0
	return RunRecord{
		ProgramName: name,
		StartedAt:   time.Now(),
		Duration:    time.Second,
		State:       program.StateFinished,
		ExitCode:    &exitCode,
	}
}

func TestHistory_StopDropsWhatIsStillQueued(t *testing.T) {
	t.Parallel()

	storage := newGateStorage()
	logged := &warnings{}
	h := newHistory(storage, logged)
	h.flushTimeout = 50 * time.Millisecond

	h.track("job")
	<-storage.started
	for range 3 {
		h.record(finishedRecord("job"))
	}

	h.stop()

	// Logged before stop returns, so nothing reaches a logger its owner closes
	// after Shutdown. The load is still in flight.
	if got := logged.count("run record lost"); got != 3 {
		t.Fatalf("stop returned with %d of 3 dropped records logged as lost", got)
	}

	close(storage.release)
	waitUntilIdle(t, h)

	if got := storage.recordCalls(); got != 0 {
		t.Fatalf("%d queued records reached the storage after stop, want none", got)
	}

	h.record(finishedRecord("job"))
	if got := storage.recordCalls(); got != 0 {
		t.Fatalf("a record reached the storage after stop, got %d calls", got)
	}
}

func TestHistory_ReadsTheStoredSummaryAfterAFullQueue(t *testing.T) {
	t.Parallel()

	storage := newGateStorage()
	for _, name := range []string{"job", "other", "lost"} {
		if err := storage.MemoryStorage.Record(t.Context(), finishedRecord(name)); err != nil {
			t.Fatalf("Record() error = %v", err)
		}
		if err := storage.MemoryStorage.Record(t.Context(), finishedRecord(name)); err != nil {
			t.Fatalf("Record() error = %v", err)
		}
	}

	h := newHistory(storage, &warnings{})
	h.maxPending = 1

	h.track("busy") // In flight, blocked.
	<-storage.started
	h.track("queued") // Fills the queue.
	h.track("job")    // Rejected.
	h.track("other")  // Rejected.
	h.track("lost")   // Rejected.
	// Rejected as well, so the storage never gets it, but it still counts.
	h.record(finishedRecord("lost"))
	close(storage.release)
	waitUntilIdle(t, h)

	// A summary asks again.
	if got := h.summary("job").Totals.Successful; got != 2 {
		t.Fatalf("job Successful = %d, want the 2 stored runs", got)
	}

	// A record asks again, and the run it records is not counted twice.
	h.record(finishedRecord("other"))
	if got := h.summary("other").Totals.Successful; got != 3 {
		t.Fatalf("other Successful = %d, want 3", got)
	}
	waitUntilIdle(t, h)
	if got := h.summary("other").Totals.Successful; got != 3 {
		t.Fatalf("other Successful = %d after the record was stored, want 3", got)
	}

	// A run whose record was lost before the stored summary was read is not in
	// that summary, and still counts.
	h.record(finishedRecord("lost"))
	waitUntilIdle(t, h)
	if got := h.summary("lost").Totals.Successful; got != 4 {
		t.Fatalf("lost Successful = %d, want 2 stored + 1 lost + 1 recorded", got)
	}
}
