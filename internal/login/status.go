package login

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// These helpers have no build tag, so that every platform's CI tests them.

const (
	// lastErrorLines is how many lines of the error log a status shows, and
	// lastErrorBytes how much of the log's end is read to find them.
	lastErrorLines = 5
	lastErrorBytes = 8 * 1024
)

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

// lastErrors returns the last lines of the error log at path and where to find
// the rest, or nothing if the log is empty or cannot be read.
func lastErrors(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return ""
	}
	start := max(0, info.Size()-lastErrorBytes)
	data, err := io.ReadAll(io.NewSectionReader(file, start, lastErrorBytes))
	if err != nil {
		return ""
	}

	text := strings.TrimSpace(string(data))
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	lines = lines[max(0, len(lines)-lastErrorLines):]
	return fmt.Sprintf("last lines of %s:\n%s", path, strings.Join(lines, "\n"))
}
