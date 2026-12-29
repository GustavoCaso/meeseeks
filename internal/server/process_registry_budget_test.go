package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

func TestOrphanStopBudget(t *testing.T) {
	t.Parallel()

	t.Run("no budget without a registry", func(t *testing.T) {
		t.Parallel()
		sockPath := filepath.Join(t.TempDir(), "meeseeks.sock")

		if got := OrphanStopBudget(sockPath); got != 0 {
			t.Fatalf("Expected 0, got %s", got)
		}
	})

	t.Run("no budget for a corrupt registry", func(t *testing.T) {
		t.Parallel()
		sockPath := filepath.Join(t.TempDir(), "meeseeks.sock")
		if err := os.WriteFile(registryPath(sockPath), []byte("not json"), 0600); err != nil {
			t.Fatalf("Failed to write registry: %v", err)
		}

		if got := OrphanStopBudget(sockPath); got != 0 {
			t.Fatalf("Expected 0, got %s", got)
		}
	})

	t.Run("longest kill grace bounds the wait", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sockPath := filepath.Join(dir, "meeseeks.sock")
		processes := []program.ProcessIdentity{
			{PID: 10, KillGrace: 5 * time.Second},
			{PID: 11, KillGrace: 30 * time.Second},
			{PID: 12, KillGrace: 10 * time.Second},
		}
		data, err := json.Marshal(processes)
		if err != nil {
			t.Fatalf("Failed to encode registry: %v", err)
		}
		if err = os.WriteFile(registryPath(sockPath), data, 0600); err != nil {
			t.Fatalf("Failed to write registry: %v", err)
		}

		if got := OrphanStopBudget(sockPath); got != 30*time.Second {
			t.Fatalf("Expected %s, got %s", 30*time.Second, got)
		}
	})
}
