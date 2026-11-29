//go:build !windows

package program

// Windows has no Unix permission bits: files always report 0666, and the
// read-only mode of a directory is ignored.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileOutput_CreatesFileOwnerOnly(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	stdoutFile := filepath.Join(tmpDir, "permissions_stdout.log")

	p := New("permission-test", "echo", Args("testing permissions"), StdoutFile(stdoutFile))

	done, err := p.Start(t.Context())
	if err != nil {
		t.Fatalf("Failed to start program: %v", err)
	}
	<-done

	// Check file permissions
	info, err := os.Stat(stdoutFile)
	if err != nil {
		t.Fatalf("Failed to stat stdout file: %v", err)
	}

	// File should be created with 0600 permissions (owner read/write only)
	expectedPerm := os.FileMode(0600)
	if info.Mode().Perm() != expectedPerm {
		t.Fatalf("Expected file permissions %v, got %v", expectedPerm, info.Mode().Perm())
	}
}

func TestFileOutputError_PermissionDenied(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	readOnlyDir := filepath.Join(tmpDir, "readonly")
	err := os.Mkdir(readOnlyDir, 0400) // Read-only directory
	if err != nil {
		t.Fatalf("Failed to create read-only directory: %v", err)
	}

	stdoutFile := filepath.Join(readOnlyDir, "stdout.log")
	p := New("permission-test", "echo", Args("test"), StdoutFile(stdoutFile))

	_, err = p.Start(t.Context())
	if err == nil {
		t.Fatal("Expected error for permission denied, got nil")
	}

	if !strings.Contains(err.Error(), "failed to open stdout file") {
		t.Fatalf("Expected error message to mention stdout file, got: %q", err.Error())
	}
}
