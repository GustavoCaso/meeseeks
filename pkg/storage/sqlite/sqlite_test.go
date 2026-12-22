package sqlite

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/storagetest"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// openForTest closes the storage before the test's directory is removed, which
// Windows requires.
func openForTest(t *testing.T, path string, limits meeseeks.Limits) *Storage {
	t.Helper()

	storage, err := Open(t.Context(), path, limits)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	return storage
}

func TestStorage(t *testing.T) {
	t.Parallel()
	storagetest.Run(t, func(t *testing.T, limits meeseeks.Limits) meeseeks.Storage {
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

	first := openForTest(t, path, meeseeks.Limits{})
	exitCode := 0
	store := func(programName string, startedAt time.Time) {
		t.Helper()
		record := meeseeks.RunRecord{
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
	base := time.Now().Add(-time.Hour)
	for minute := range 3 {
		store("job", base.Add(time.Duration(minute)*time.Minute))
	}
	store("old", base.Add(-24*time.Hour))
	if err := first.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database is not at the given path: %v", err)
	}

	second := openForTest(t, path, meeseeks.Limits{MaxAge: 2 * time.Hour, MaxRecordsPerProgram: 2})
	for name, want := range map[string]int{"job": 2, "old": 0} {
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
		!summary.Last.StartedAt.Equal(base.Add(2*time.Minute).Round(0)) {
		t.Fatalf("Summary() after reopening = %+v, want 3 successes and the last record", summary)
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
				_ = openForTest(t, path, meeseeks.Limits{}).Close()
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
			name: "corrupted file",
			prepare: func(t *testing.T, path string) {
				garbage := strings.Repeat("not a database ", 1000)
				if err := os.WriteFile(path, []byte(garbage), 0600); err != nil {
					t.Fatalf("write file: %v", err)
				}
			},
			want: "file is not a database",
		},
		{
			name: "directory",
			prepare: func(t *testing.T, path string) {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatalf("create directory: %v", err)
				}
			},
			want: "open database",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "meeseeks.db")
			tt.prepare(t, path)

			storage, err := Open(t.Context(), path, meeseeks.Limits{})
			if err == nil {
				_ = storage.Close()
				t.Fatal("Open() succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), path) {
				t.Fatalf("Open() error = %q, want it to contain %q and the path", err, tt.want)
			}
		})
	}
}
