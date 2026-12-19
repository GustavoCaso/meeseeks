package program

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadBootID(t *testing.T) {
	t.Parallel()

	const want = "1990adfe-4fdc-4119-8fed-581aa8c9191e"
	path := filepath.Join(t.TempDir(), "boot_id")
	if err := os.WriteFile(path, []byte(want+"\n"), 0o600); err != nil {
		t.Fatalf("write boot ID: %v", err)
	}

	got, err := readBootID(path)
	if err != nil {
		t.Fatalf("readBootID() error = %v", err)
	}
	if got != want {
		t.Fatalf("readBootID() = %q, want %q", got, want)
	}
}

func TestReadBootID_FailsWithoutAnID(t *testing.T) {
	t.Parallel()

	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatalf("write boot ID: %v", err)
	}

	for _, path := range []string{empty, filepath.Join(t.TempDir(), "missing")} {
		if got, err := readBootID(path); err == nil {
			t.Fatalf("readBootID(%s) = %q, want an error", path, got)
		}
	}
}

func TestCurrentBootID_IsStableWithinABoot(t *testing.T) {
	t.Parallel()

	first, err := currentBootID()
	if err != nil {
		t.Fatalf("currentBootID() error = %v", err)
	}
	second, err := currentBootID()
	if err != nil {
		t.Fatalf("currentBootID() error = %v", err)
	}
	if first == "" || first != second {
		t.Fatalf("currentBootID() = %q then %q, want one non-empty ID", first, second)
	}
}
