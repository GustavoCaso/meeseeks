package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/storage"
)

// lock holds an exclusive lock on the database at path until the test ends.
func lock(t *testing.T, path string) {
	t.Helper()

	db, err := sql.Open("sqlite", dataSource(path))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(t.Context(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatalf("lock database: %v", err)
	}
}

func TestOpen_ReportsAHealthyDatabaseItCannotUseAsUnavailable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		timeout time.Duration
		block   func(t *testing.T, path string)
	}{
		// Longer than the busy timeout, so SQLite itself reports the lock.
		{name: "locked", timeout: time.Minute, block: lock},
		{name: "deadline while locked", timeout: 200 * time.Millisecond, block: lock},
		{
			name:    "not permitted",
			timeout: time.Minute,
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

			ctx, cancel := context.WithTimeout(t.Context(), tt.timeout)
			defer cancel()
			db, err := Open(ctx, path, storage.Limits{})
			if err == nil {
				_ = db.Close()
			}
			if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), path) {
				t.Fatalf("Open() error = %v, want %v and the path", err, ErrUnavailable)
			}
		})
	}
}
