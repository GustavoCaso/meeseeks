package storage

import (
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// AssertStorageLogic checks the storages that open returns. Each call must return an empty one.
func AssertStorageLogic(t *testing.T, open func(*testing.T, Limits) Storage) {
	t.Helper()

	t.Run("returns every field of a record", func(t *testing.T) {
		storage := open(t, Limits{})
		want := successfulRun("job", time.Now().Add(-time.Hour))
		exitCode := -1
		want.Retry = 2
		want.State = program.StateCancelled
		want.ExitCode = &exitCode
		want.Interrupted = true
		want.CPUTime = 3 * time.Second
		want.PeakMemoryBytes = 4096
		want.PeakProcesses = 5
		want.PeakThreads = 6
		store(t, storage, want)

		records := read(t, storage, "job", time.Time{})
		if len(records) != 1 {
			t.Fatalf("got %d records, want 1", len(records))
		}
		requireSame(t, records[0], want)

		last := summary(t, storage).Last
		if last == nil {
			t.Fatal("Summary().Last = nil, want the record")
		}
		requireSame(t, *last, want)
	})

	t.Run("keeps a launch without a process apart from exit code 0", func(t *testing.T) {
		storage := open(t, Limits{})
		failed := successfulRun("job", time.Now())
		failed.State = program.StateError
		failed.ExitCode = nil
		store(t, storage, failed)

		if got := read(t, storage, "job", time.Time{})[0].ExitCode; got != nil {
			t.Fatalf("ExitCode = %d, want nil", *got)
		}
	})

	t.Run("returns a program's records by start time", func(t *testing.T) {
		storage := open(t, Limits{})
		base := now().Add(-time.Hour)
		// Out of order, as when a replaced run ends after its successor.
		for _, minute := range []int{2, 0, 1} {
			store(t, storage, successfulRun("job", base.Add(time.Duration(minute)*time.Minute)))
		}
		store(t, storage, successfulRun("other", base.Add(time.Minute)))

		records := read(t, storage, "job", base.Add(time.Minute))
		if len(records) != 2 ||
			!records[0].StartedAt.Equal(base.Add(time.Minute)) ||
			!records[1].StartedAt.Equal(base.Add(2*time.Minute)) {
			t.Fatalf("records since minute 1 = %+v, want minutes 1 and 2", records)
		}
		if last := summary(t, storage).Last; !last.StartedAt.Equal(base.Add(time.Minute)) {
			t.Fatalf(
				"last record started at %s, want minute 1, which was stored last",
				last.StartedAt,
			)
		}
	})

	t.Run("compares with times far from now", func(t *testing.T) {
		storage := open(t, Limits{})
		store(t, storage, successfulRun("job", time.Now()))

		for year, want := range map[int]int{1: 1, 1500: 1, 2400: 0} {
			since := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
			if got := len(read(t, storage, "job", since)); got != want {
				t.Errorf("got %d records since year %d, want %d", got, year, want)
			}
		}
	})

	t.Run("finds a run by its exact start time", func(t *testing.T) {
		storage := open(t, Limits{})
		run := successfulRun("job", time.Now())
		run.StartedAt = run.StartedAt.Add(999 * time.Nanosecond)
		store(t, storage, run)

		if got := len(read(t, storage, "job", run.StartedAt)); got != 1 {
			t.Fatalf("got %d records since the run started, want 1", got)
		}
	})

	t.Run("is empty for an unknown program", func(t *testing.T) {
		storage := open(t, Limits{})
		if records := read(t, storage, "job", time.Time{}); len(records) != 0 {
			t.Fatalf("records = %+v, want none", records)
		}
		if got := summary(t, storage); got != (Summary{}) {
			t.Fatalf("Summary() = %+v, want it empty", got)
		}
	})

	t.Run("deletes the oldest records past the record limit", func(t *testing.T) {
		storage := open(t, Limits{MaxRecordsPerProgram: 2})
		base := now().Add(-time.Hour)
		for minute := range 3 {
			store(t, storage, successfulRun("job", base.Add(time.Duration(minute)*time.Minute)))
		}
		store(t, storage, successfulRun("other", base))

		records := read(t, storage, "job", time.Time{})
		if len(records) != 2 || !records[0].StartedAt.Equal(base.Add(time.Minute)) {
			t.Fatalf("records = %+v, want the two newest", records)
		}
		if got := len(read(t, storage, "other", time.Time{})); got != 1 {
			t.Fatalf("other program has %d records, want 1", got)
		}
		if got := summary(t, storage).Totals.Successful; got != 3 {
			t.Fatalf("Successful = %d after deleting a record, want 3", got)
		}
	})

	t.Run("prefers new records to ones written while the clock was ahead", func(t *testing.T) {
		storage := open(t, Limits{MaxRecordsPerProgram: 2})
		now := now()
		ahead := now.Add(100 * 24 * time.Hour)
		store(t, storage,
			successfulRun("job", ahead), successfulRun("job", ahead.Add(time.Minute)),
			successfulRun("job", now))

		if last := summary(t, storage).Last; last == nil || !last.StartedAt.Equal(now) {
			t.Fatalf("Summary().Last = %+v, want the record stored last", last)
		}
		store(t, storage, successfulRun("job", now.Add(time.Minute)))
		records := read(t, storage, "job", time.Time{})
		if len(records) != 2 || !records[0].StartedAt.Equal(now) ||
			!records[1].StartedAt.Equal(now.Add(time.Minute)) {
			t.Fatalf("records = %+v, want the two stored last", records)
		}
	})

	t.Run("deletes the records of runs that ended before the age limit", func(t *testing.T) {
		storage := open(t, Limits{MaxAge: time.Hour})
		expired := successfulRun("job", time.Now().Add(-3*time.Hour))
		// Long enough to look unexpired if its unit differed from the start time's.
		expired.Duration = time.Minute
		long := successfulRun("server", time.Now().Add(-3*time.Hour))
		long.Duration = 3 * time.Hour
		store(t, storage, expired, successfulRun("job", time.Now()), long)

		if records := read(t, storage, "job", time.Time{}); len(records) != 1 ||
			records[0].StartedAt.Equal(expired.StartedAt) {
			t.Fatalf("records = %+v, want only the expired one deleted", records)
		}
		if got := summary(t, storage).Totals.Successful; got != 2 {
			t.Fatalf("Successful = %d after deleting a record, want 2", got)
		}
		if got := len(read(t, storage, "server", time.Time{})); got != 1 {
			t.Fatalf("the long run that just ended has %d records, want 1", got)
		}
	})

	t.Run("keeps a program's last record past the age limit", func(t *testing.T) {
		storage := open(t, Limits{MaxAge: time.Hour})
		last := successfulRun("job", time.Now().Add(-3*time.Hour))
		store(t, storage,
			successfulRun("job", time.Now().Add(-4*time.Hour)), last,
			successfulRun("other", time.Now()))

		records := read(t, storage, "job", time.Time{})
		if len(records) != 1 || !records[0].StartedAt.Equal(last.StartedAt) {
			t.Fatalf("records = %+v, want only the last one", records)
		}
		if got := summary(t, storage).Last; got == nil || !got.StartedAt.Equal(last.StartedAt) {
			t.Fatalf("Summary().Last = %+v, want the expired last record", got)
		}
	})

	t.Run("counts totals", func(t *testing.T) {
		storage := open(t, Limits{})
		failed, retried, interrupted := successfulRun(
			"job",
			time.Now(),
		), successfulRun(
			"job",
			time.Now(),
		),
			successfulRun(
				"job",
				time.Now(),
			)
		failed.State = program.StateError
		retried.Retry = 1
		interrupted.State = program.StateCancelled
		interrupted.Interrupted = true
		store(t, storage, failed, retried, interrupted)

		want := Totals{Successful: 1, Failed: 1, Retries: 1}
		if got := summary(t, storage).Totals; got != want {
			t.Fatalf("Totals = %+v, want %+v", got, want)
		}
	})
}

// now returns the current time to the microsecond, which every storage keeps.
func now() time.Time {
	return time.Now().Truncate(time.Microsecond)
}

// successfulRun returns the record of a successful run that took one second.
func successfulRun(programName string, startedAt time.Time) RunRecord {
	exitCode := 0
	return RunRecord{
		ProgramName: programName,
		StartedAt:   startedAt.Truncate(time.Microsecond),
		Duration:    time.Second,
		State:       program.StateFinished,
		ExitCode:    &exitCode,
	}
}

// store records runs and fails the test on an error.
func store(t *testing.T, storage Storage, records ...RunRecord) {
	t.Helper()
	for _, record := range records {
		if err := storage.Store(t.Context(), record); err != nil {
			t.Fatalf("Store() error = %v", err)
		}
	}
}

func read(
	t *testing.T,
	storage Storage,
	programName string,
	since time.Time,
) []RunRecord {
	t.Helper()
	records, err := storage.RecordsSince(t.Context(), programName, since)
	if err != nil {
		t.Fatalf("RecordsSince() error = %v", err)
	}
	return records
}

// summary returns the summary of the program named job.
func summary(t *testing.T, storage Storage) Summary {
	t.Helper()
	got, err := storage.Summary(t.Context(), "job")
	if err != nil {
		t.Fatalf("Summary() error = %v", err)
	}
	return got
}

func requireSame(t *testing.T, got, want RunRecord) {
	t.Helper()
	if got.ExitCode == nil || want.ExitCode == nil || *got.ExitCode != *want.ExitCode {
		t.Fatalf("ExitCode = %v, want %v", got.ExitCode, want.ExitCode)
	}
	if !got.StartedAt.Equal(want.StartedAt) {
		t.Fatalf("StartedAt = %s, want %s", got.StartedAt, want.StartedAt)
	}
	got.ExitCode, want.ExitCode = nil, nil
	got.StartedAt, want.StartedAt = time.Time{}, time.Time{}
	if got != want {
		t.Fatalf("record = %+v, want %+v", got, want)
	}
}
