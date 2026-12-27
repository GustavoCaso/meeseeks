//go:build darwin

package login

import (
	"os"
	"path/filepath"
	"strings"
)

// LaunchAgentLabel is the launchd label of the macOS launch agent that runs the daemon.
const LaunchAgentLabel = "com.meeseeks"

// launchdStateIsRunning reports whether the output of "launchctl print" for a
// service says that its process is running. Other states include "not running"
// and "spawn scheduled", which is a crashed service about to restart.
func launchdStateIsRunning(output string) bool {
	for line := range strings.Lines(output) {
		// The service's own state comes before those of nested objects.
		if state, found := strings.CutPrefix(strings.TrimSpace(line), "state = "); found {
			return state == "running"
		}
	}
	return false
}

// LaunchAgentPath returns the path of the macOS launch agent plist. Tests override
// its directory with MEESEEKS_TEST_LOGIN_DIR.
func LaunchAgentPath() string {
	testDir, ok := os.LookupEnv("MEESEEKS_TEST_LOGIN_DIR")
	if ok {
		return filepath.Join(testDir, LaunchAgentLabel+".plist")
	}

	homeDir, _ := os.UserHomeDir()
	return filepath.Join(homeDir, "Library", "LaunchAgents", LaunchAgentLabel+".plist")
}
