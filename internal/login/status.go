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

// addLogs fills in what the daemon's log files tell about it.
func (s *ServiceStatus) addLogs() {
	if info, err := os.Stat(getLogPath("out")); err == nil {
		s.LastRun = info.ModTime()
	}

	// The error log is only appended to, so for a running daemon it holds nothing
	// but the errors of earlier starts.
	if !s.Running {
		s.Error = lastErrors(getLogPath("error"))
	}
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

// taskIsRunning reports whether the output of "schtasks /query /fo LIST" says that
// the task is running. Only the status counts, because the verbose output also has
// a setting named "Stop If Still Running".
func taskIsRunning(output string) bool {
	for line := range strings.Lines(output) {
		state, found := strings.CutPrefix(strings.TrimSpace(line), "Status:")
		if found && strings.TrimSpace(state) == "Running" {
			return true
		}
	}
	return false
}
