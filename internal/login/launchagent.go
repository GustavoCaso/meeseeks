//go:build darwin

package login

import (
	"os"
	"path/filepath"
)

// LaunchAgentLabel is the launchd label of the macOS launch agent that runs the daemon.
const LaunchAgentLabel = "com.meeseeks"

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
