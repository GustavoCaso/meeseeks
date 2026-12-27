package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/program"
	"github.com/GustavoCaso/meeseeks/pkg/storage"
)

// openForTest closes the storage before the test's directory is removed, which
// Windows requires.
func openForTest(t *testing.T, path string, limits storage.Limits) *Storage {
	t.Helper()

	db, err := Open(t.Context(), path, limits)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestStorage(t *testing.T) {
	t.Parallel()
	storage.AssertStorageLogic(t, func(t *testing.T, limits storage.Limits) storage.Storage {
		return openForTest(t, filepath.Join(t.TempDir(), "meeseeks.db"), limits)
	})
}

func TestOpen_KeepsRecordsAndAppliesNewLimits(t *testing.T) {
	t.Parallel()

	// Characters that mean something in a URI.
	dir := filepath.Join(t.TempDir(), "100% #1 dir")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatalf("create directory: %v", err)
	}
	path := filepath.Join(dir, "meeseeks.db")

	first := openForTest(t, path, storage.Limits{})
	exitCode := 0
	store := func(programName string, startedAt time.Time) {
		t.Helper()
		record := storage.RunRecord{
			ProgramName: programName,
			StartedAt:   startedAt.Round(0),
			Duration:    time.Second,
			State:       program.StateFinished,
			ExitCode:    &exitCode,
		}
		if err := first.Store(t.Context(), record); err != nil {
			t.Fatalf("Store() error = %v", err)
		}
	}
	base := time.Now().Truncate(time.Microsecond).Add(-time.Hour)
	for minute := range 3 {
		store("job", base.Add(time.Duration(minute)*time.Minute))
	}
	store("old", base.Add(-25*time.Hour))
	store("old", base.Add(-24*time.Hour))
	if err := first.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database is not at the given path: %v", err)
	}

	second := openForTest(t, path, storage.Limits{MaxAge: 2 * time.Hour, MaxRecordsPerProgram: 2})
	for name, want := range map[string]int{"job": 2, "old": 1} {
		records, err := second.RecordsSince(t.Context(), name, time.Time{})
		if err != nil {
			t.Fatalf("RecordsSince() error = %v", err)
		}
		if len(records) != want {
			t.Errorf("%s has %d records after reopening, want %d", name, len(records), want)
		}
	}
	summary, err := second.Summary(t.Context(), "job")
	if err != nil {
		t.Fatalf("Summary() error = %v", err)
	}
	if summary.Totals.Successful != 3 || summary.Last == nil ||
		!summary.Last.StartedAt.Equal(base.Add(2*time.Minute)) {
		t.Fatalf("Summary() after reopening = %+v, want 3 successes and the last record", summary)
	}
}

// storeRuns stores count successful runs of a program, one minute apart.
func storeRuns(t *testing.T, s *Storage, programName string, first time.Time, count int) {
	t.Helper()
	for minute := range count {
		record := storage.RunRecord{
			ProgramName: programName,
			StartedAt:   first.Add(time.Duration(minute) * time.Minute).Round(0),
			Duration:    time.Second,
			State:       program.StateFinished,
		}
		if err := s.Store(t.Context(), record); err != nil {
			t.Fatalf("Store() error = %v", err)
		}
	}
}

func TestOpen_CreatesTablesThatRejectWrongTypes(t *testing.T) {
	t.Parallel()

	db := openForTest(t, filepath.Join(t.TempDir(), "meeseeks.db"), storage.Limits{})
	storeRuns(t, db, "job", time.Now(), 1)

	for _, statement := range []string{
		"UPDATE run_records SET started_at = 'today'",
		"UPDATE totals SET successful = 'many'",
	} {
		if _, err := db.db.ExecContext(t.Context(), statement); err == nil {
			t.Errorf("%s succeeded, want an error", statement)
		}
	}
}

func requireRecords(t *testing.T, s *Storage, programName string, want int) {
	t.Helper()
	records, err := s.RecordsSince(t.Context(), programName, time.Time{})
	if err != nil {
		t.Fatalf("RecordsSince() error = %v", err)
	}
	if len(records) != want {
		t.Fatalf("%s has %d records, want %d", programName, len(records), want)
	}
}

func TestTrim_DeletesABacklogLargerThanABatch(t *testing.T) {
	t.Parallel()

	db := openForTest(t, filepath.Join(t.TempDir(), "meeseeks.db"), storage.Limits{})
	storeRuns(t, db, "old", time.Now().Add(-24*time.Hour), 6)
	storeRuns(t, db, "job", time.Now().Add(-time.Hour), 7)
	db.trimBatch = 2
	db.limits = storage.Limits{MaxAge: 2 * time.Hour, MaxRecordsPerProgram: 3}

	if err := db.trim(t.Context()); err != nil {
		t.Fatalf("trim() error = %v", err)
	}
	requireRecords(t, db, "old", 1)
	requireRecords(t, db, "job", 3)
}

func TestTrim_LeavesTheRestToStoreWhenItRunsOutOfTime(t *testing.T) {
	t.Parallel()

	db := openForTest(t, filepath.Join(t.TempDir(), "meeseeks.db"), storage.Limits{})
	base := time.Now().Add(-time.Hour)
	storeRuns(t, db, "job", base, 7)
	db.trimBatch = 2
	db.limits = storage.Limits{MaxRecordsPerProgram: 3}

	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if err := db.trim(expired); err != nil {
		t.Fatalf("trim() past its deadline error = %v, want nil", err)
	}
	requireRecords(t, db, "job", 7)

	// Each Store adds one record and deletes a batch of two.
	for _, want := range []int{6, 5, 4, 3, 3} {
		storeRuns(t, db, "job", time.Now(), 1)
		requireRecords(t, db, "job", want)
	}
}

func TestTrim_FailsWhenCancelled(t *testing.T) {
	t.Parallel()

	db := openForTest(t, filepath.Join(t.TempDir(), "meeseeks.db"), storage.Limits{MaxAge: 1})
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := db.trim(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("trim() error = %v, want %v", err, context.Canceled)
	}
}

// damageSecondPage leaves the header and the schema, on the first page, intact.
func damageSecondPage(t *testing.T, path string) {
	t.Helper()

	const pageSize = 4096
	file, err := os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		t.Fatalf("open file: %v", err)
	}
	defer file.Close()
	if _, err = file.WriteAt(bytes.Repeat([]byte{0xff}, pageSize), pageSize); err != nil {
		t.Fatalf("damage page: %v", err)
	}
}

func TestOpen_RejectsWhatItDoesNotUnderstand(t *testing.T) {
	t.Parallel()

	execute := func(t *testing.T, path, statement string) {
		t.Helper()
		db, err := sql.Open("sqlite", dataSource(path))
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer db.Close()
		if _, err = db.ExecContext(t.Context(), statement); err != nil {
			t.Fatalf("execute %q: %v", statement, err)
		}
	}

	tests := []struct {
		name    string
		prepare func(t *testing.T, path string)
		want    string
	}{
		{
			name: "newer layout",
			prepare: func(t *testing.T, path string) {
				_ = openForTest(t, path, storage.Limits{}).Close()
				execute(t, path, "PRAGMA user_version = 2")
			},
			want: "layout version 2 was written by a newer meeseeks",
		},
		{
			name: "another application's database",
			prepare: func(t *testing.T, path string) {
				execute(t, path, "CREATE TABLE notes (body TEXT)")
			},
			want: "not a meeseeks database",
		},
		{
			name: "another application's database with our layout version",
			prepare: func(t *testing.T, path string) {
				execute(t, path, "CREATE TABLE notes (body TEXT); PRAGMA user_version = 1")
			},
			want: "not a meeseeks database",
		},
		{
			name: "empty database of another application",
			prepare: func(t *testing.T, path string) {
				execute(t, path, "PRAGMA application_id = 42")
			},
			want: "not a meeseeks database",
		},
		{
			name: "damaged page",
			prepare: func(t *testing.T, path string) {
				_ = openForTest(t, path, storage.Limits{}).Close()
				damageSecondPage(t, path)
			},
			want: "database is damaged",
		},
		{
			name: "corrupted file",
			prepare: func(t *testing.T, path string) {
				garbage := strings.Repeat("not a database ", 1000)
				if err := os.WriteFile(path, []byte(garbage), 0600); err != nil {
					t.Fatalf("write file: %v", err)
				}
			},
			want: "file is not a database",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "meeseeks.db")
			tt.prepare(t, path)

			db, err := Open(t.Context(), path, storage.Limits{})
			if err == nil {
				_ = db.Close()
				t.Fatal("Open() succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), path) {
				t.Fatalf("Open() error = %q, want it to contain %q and the path", err, tt.want)
			}
			if !errors.Is(err, ErrUnusable) {
				t.Fatalf("Open() error = %q, want %q", err, ErrUnusable)
			}
		})
	}
}

func TestOpen_DoesNotBlameAHealthyDatabase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		block func(t *testing.T, path string)
	}{
		{
			name: "locked",
			block: func(t *testing.T, path string) {
				db, err := sql.Open("sqlite", dataSource(path))
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				t.Cleanup(func() { _ = db.Close() })
				if _, err = db.ExecContext(t.Context(), "BEGIN EXCLUSIVE"); err != nil {
					t.Fatalf("lock database: %v", err)
				}
			},
		},
		{
			name: "not permitted",
			block: func(t *testing.T, path string) {
				if os.Geteuid() == 0 {
					t.Skip("root may write to every file")
				}
				if err := os.Chmod(path, 0400); err != nil {
					t.Fatalf("change mode: %v", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "meeseeks.db")
			_ = openForTest(t, path, storage.Limits{}).Close()
			tt.block(t, path)

			// Shorter than the busy timeout, so the test does not wait for it.
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			db, err := Open(ctx, path, storage.Limits{})
			if err == nil {
				_ = db.Close()
				t.Fatal("Open() succeeded, want an error")
			}
			if errors.Is(err, ErrUnusable) || !strings.Contains(err.Error(), path) {
				t.Fatalf("Open() error = %q, want the path and not %q", err, ErrUnusable)
			}
		})
	}
}
