package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/GustavoCaso/meeseeks/internal/format"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

func getMeeseeksDir() string {
	if dir := os.Getenv("MEESEEKS_CONFIG_DIR"); dir != "" {
		return dir
	}
	homeDir, _ := os.UserHomeDir()
	return filepath.Join(homeDir, ".config", "meeseeks")
}

func getSocketPath() string {
	return filepath.Join(getMeeseeksDir(), "meeseeks.sock")
}

func getPidFile() string {
	return filepath.Join(getMeeseeksDir(), "meeseeks.pid")
}

func getDefaultConfigPath() string {
	return filepath.Join(getMeeseeksDir(), "config.yaml")
}

func getLogFilePath() string {
	return filepath.Join(getMeeseeksDir(), "meeseeks.log")
}

func getInternalStdoutFile() (*os.File, error) {
	filePath := getLogFilePath()
	if err := os.MkdirAll(filepath.Dir(filePath), 0750); err != nil {
		return nil, fmt.Errorf("failed to create log directory: %w", err)
	}
	file, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	return file, nil
}

func writePidFile(pidFile string, pid int) error {
	if err := os.MkdirAll(filepath.Dir(pidFile), 0750); err != nil {
		return fmt.Errorf("failed to create PID directory: %w", err)
	}
	return os.WriteFile(pidFile, []byte(strconv.Itoa(pid)), 0600)
}

func readPidFile(pidFile string) (int, error) {
	data, err := os.ReadFile(pidFile)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(data)))
}

// lastLogLineSince returns the last line added to the daemon log after offset,
// which is the error message when the daemon fails during startup. The log is
// never rotated, so only the bytes after offset are read instead of the whole
// file.
func lastLogLineSince(offset int64) string {
	file, err := os.Open(getLogFilePath())
	if err != nil {
		return "unknown error"
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil || offset > info.Size() {
		return "unknown error"
	}

	if _, err = file.Seek(offset, io.SeekStart); err != nil {
		return "unknown error"
	}

	data, err := io.ReadAll(file)
	if err != nil {
		return "unknown error"
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	return strings.TrimPrefix(lines[len(lines)-1], "Error: ")
}

func formatStatisticsAsTable(data any, programName string) error {
	jsonBytes, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to marshal data: %w", err)
	}
	programStatistics := map[string]meeseeks.Statistics{}
	if programName != "" {
		var programStatistic = meeseeks.Statistics{}

		err = json.Unmarshal(jsonBytes, &programStatistic)
		if err != nil {
			return err
		}

		programStatistics[programName] = programStatistic
	} else {
		var programsStatistic = map[string]meeseeks.Statistics{}

		err = json.Unmarshal(jsonBytes, &programsStatistic)
		if err != nil {
			return err
		}

		programStatistics = programsStatistic
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(
		w,
		"NAME\tSTATUS\tPID\tUPTIME\tCPU\tMEMORY\tEXIT\tSUCCESS\tFAILED\tRETRIES\tINTERVAL\tLAST RUN AT\tNEXT RUN\n",
	)
	fmt.Fprintf(
		w,
		"----\t------\t---\t------\t---\t------\t----\t-------\t------\t-------\t--------\t-----------\t--------\n",
	)

	for _, name := range slices.Sorted(maps.Keys(programStatistics)) {
		stats := programStatistics[name]
		interval := "no"

		if stats.Interval != "" {
			interval = stats.Interval
		}

		lastRunAt := "-"
		if stats.LastRunAt != "" {
			lastRunAt = stats.LastRunAt
		}

		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%d\t%s\t%s\t%s\n",
			truncateString(stats.ProgramName, 20),
			stats.State,
			strings.Join(metricsColumns(stats.Metrics), "\t"),
			stats.Successful,
			stats.Failed,
			stats.Retries,
			truncateString(interval, 10),
			lastRunAt,
			stats.NextRunAt,
		)
	}

	return w.Flush()
}

// metricsColumns returns the PID, UPTIME, CPU, MEMORY and EXIT columns. A value
// that is not available is shown as a dash.
func metricsColumns(metrics program.Metrics) []string {
	pid, uptime, cpu, memory, exit := "-", "-", "-", "-", "-"

	if process := metrics.Process; process != nil {
		pid = strconv.Itoa(process.PID)
		uptime = format.Duration(process.Uptime)
		if process.Usage != nil {
			cpu = format.Percent(process.Usage.CPUPercent)
			memory = format.Bytes(process.Usage.MemoryBytes)
		}
	}
	if metrics.LastExit != nil {
		exit = strconv.Itoa(metrics.LastExit.ExitCode)
	}

	return []string{pid, uptime, cpu, memory, exit}
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
