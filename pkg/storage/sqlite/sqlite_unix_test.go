//go:build !windows

package sqlite

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/GustavoCaso/meeseeks/pkg/storage"
)

// Windows has no permission bits to check.
func TestOpen_CreatesTheDatabaseReadableOnlyByItsOwner(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "meeseeks.db")
	openForTest(t, path, storage.Limits{})

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("database mode = %04o, want 0600", got)
	}
}
