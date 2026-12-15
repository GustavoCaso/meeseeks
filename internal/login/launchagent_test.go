//go:build darwin

package login

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLaunchAgentPath(t *testing.T) {
	t.Run("test override", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("MEESEEKS_TEST_LOGIN_DIR", dir)
		if got, want := LaunchAgentPath(), filepath.Join(dir, "com.meeseeks.plist"); got != want {
			t.Fatalf("LaunchAgentPath() = %q, want %q", got, want)
		}
	})
	t.Run("home", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("MEESEEKS_TEST_LOGIN_DIR", "")
		if err := os.Unsetenv("MEESEEKS_TEST_LOGIN_DIR"); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(home, "Library", "LaunchAgents", "com.meeseeks.plist")
		if got := LaunchAgentPath(); got != want {
			t.Fatalf("LaunchAgentPath() = %q, want %q", got, want)
		}
	})
}
