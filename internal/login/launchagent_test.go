//go:build darwin

package login

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLaunchdStateIsRunning(t *testing.T) {
	t.Parallel()

	output := func(state string) string {
		return "gui/501/com.meeseeks = {\n\tactive count = 1\n\ttype = LaunchAgent\n" +
			"\tstate = " + state + "\n\n\tprogram = /usr/local/bin/meeseeks\n" +
			"\tendpoints = {\n\t\tstate = running\n\t}\n}\n"
	}
	tests := map[string]bool{
		output("running"):         true,
		output("not running"):     false,
		output("spawn scheduled"): false,
		"":                        false,
	}
	for text, want := range tests {
		if got := launchdStateIsRunning(text); got != want {
			t.Errorf("launchdStateIsRunning(%q) = %t, want %t", text, got, want)
		}
	}
}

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
