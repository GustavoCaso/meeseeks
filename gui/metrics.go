package main

import (
	"cmp"
	"slices"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/format"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// ProcessRow is one process of a program's process tree.
type ProcessRow struct {
	PID     int    `json:"pid"`
	Name    string `json:"name"`
	Depth   int    `json:"depth"`
	CPU     string `json:"cpu"`
	Memory  string `json:"memory"`
	Threads int    `json:"threads"`
}

// ProcessView is the display form of a program's running process.
type ProcessView struct {
	PID         int          `json:"pid"`
	Sampled     bool         `json:"sampled"` // false until the first usage sample
	CPU         string       `json:"cpu"`
	CPUPercent  float64      `json:"cpuPercent"`
	CPUTime     string       `json:"cpuTime"`
	Memory      string       `json:"memory"`
	MemoryBytes uint64       `json:"memoryBytes"`
	PeakMemory  string       `json:"peakMemory"`
	Threads     int          `json:"threads"`
	Processes   []ProcessRow `json:"processes"` // never nil
}

// ExitView is the display form of a program's last completed process.
type ExitView struct {
	ExitCode      int    `json:"exitCode"`
	StartedAt     string `json:"startedAt"` // "" when unknown
	EndedAt       string `json:"endedAt"`   // "" when unknown
	Duration      string `json:"duration"`
	CPUTime       string `json:"cpuTime"`
	AverageCPU    string `json:"averageCpu"` // "" when Duration is 0
	PeakMemory    string `json:"peakMemory"` // "" when never sampled
	PeakProcesses int    `json:"peakProcesses"`
	PeakThreads   int    `json:"peakThreads"`
}

// formatTime formats t as RFC 3339 for the frontend to display, or returns "" for the zero time.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

// daemonTime converts a time the daemon formatted in local time to RFC 3339. It returns ""
// for a time that is empty, never set or not understood.
func daemonTime(value string) string {
	if value == "" || value == neverRun {
		return ""
	}
	parsed, err := time.ParseInLocation(time.DateTime, value, time.Local)
	if err != nil {
		return ""
	}
	return formatTime(parsed)
}

// processView converts process metrics to their display form. It returns nil for nil.
func processView(process *program.ProcessMetrics) *ProcessView {
	if process == nil {
		return nil
	}

	view := &ProcessView{
		PID:       process.PID,
		Processes: []ProcessRow{},
	}
	if usage := process.Usage; usage != nil {
		view.Sampled = true
		view.CPU = format.Percent(usage.CPUPercent)
		view.CPUPercent = usage.CPUPercent
		view.CPUTime = format.Duration(usage.CPUTime)
		view.Memory = format.Bytes(usage.MemoryBytes)
		view.MemoryBytes = usage.MemoryBytes
		view.PeakMemory = format.Bytes(usage.PeakMemoryBytes)
		view.Threads = usage.Threads
		view.Processes = processRows(usage.Processes, process.PID)
	}
	return view
}

// exitView converts exit metrics to their display form. It returns nil for nil.
func exitView(exit *program.ExitMetrics) *ExitView {
	if exit == nil {
		return nil
	}

	view := &ExitView{
		ExitCode:      exit.ExitCode,
		Duration:      format.Duration(exit.Duration),
		CPUTime:       format.Duration(exit.CPUTime),
		PeakProcesses: exit.PeakProcesses,
		PeakThreads:   exit.PeakThreads,
	}
	if !exit.StartedAt.IsZero() {
		view.StartedAt = formatTime(exit.StartedAt)
		view.EndedAt = formatTime(exit.StartedAt.Add(exit.Duration))
	}
	if exit.Duration > 0 {
		view.AverageCPU = format.Percent(100 * exit.CPUTime.Seconds() / exit.Duration.Seconds())
	}
	if exit.PeakMemoryBytes > 0 {
		view.PeakMemory = format.Bytes(exit.PeakMemoryBytes)
	}
	return view
}

// processRows orders processes so each follows its parent. The leader comes
// first. A process whose parent is not listed starts its own tree.
func processRows(processes []program.ProcessUsage, leaderPID int) []ProcessRow {
	listed := make(map[int]bool, len(processes))
	children := make(map[int][]program.ProcessUsage)
	for _, process := range processes {
		listed[process.PID] = true
		children[process.ParentPID] = append(children[process.ParentPID], process)
	}

	rows := make([]ProcessRow, 0, len(processes))
	visited := make(map[int]bool, len(processes))

	var visit func(process program.ProcessUsage, depth int)
	visit = func(process program.ProcessUsage, depth int) {
		visited[process.PID] = true
		rows = append(rows, ProcessRow{
			PID:     process.PID,
			Name:    process.Name,
			Depth:   depth,
			CPU:     format.Percent(process.CPUPercent),
			Memory:  format.Bytes(process.MemoryBytes),
			Threads: process.Threads,
		})

		// A reused PID can form a cycle, so a visited child is never visited again.
		for _, child := range children[process.PID] {
			if !visited[child.PID] {
				visit(child, depth+1)
			}
		}
	}

	roots := slices.Clone(processes)
	slices.SortStableFunc(roots, func(a, b program.ProcessUsage) int {
		return cmp.Compare(rootRank(a, leaderPID, listed), rootRank(b, leaderPID, listed))
	})
	for _, process := range roots {
		if !visited[process.PID] {
			visit(process, 0)
		}
	}
	return rows
}

// rootRank orders the candidates for the top of a tree. A process with a listed
// parent comes last, so it only becomes a root if it is part of a cycle.
func rootRank(process program.ProcessUsage, leaderPID int, listed map[int]bool) int {
	switch {
	case process.PID == leaderPID:
		return 0
	case !listed[process.ParentPID]:
		return 1
	default:
		return 2
	}
}

const historyLength = 60 // 2 minutes at the 2s poll interval

// usageHistory holds the recent usage samples of one process.
type usageHistory struct {
	pid    int
	cpu    []float64
	memory []uint64
}

// applyHistory records the usage of each sampled program and attaches its recent
// samples to programs. A program that is not running, or runs under a new PID,
// starts over. Programs absent from programs are dropped.
func applyHistory(history map[string]usageHistory, programs []Program) map[string]usageHistory {
	next := make(map[string]usageHistory, len(programs))
	for i := range programs {
		process := programs[i].Process
		if process == nil || !process.Sampled {
			programs[i].CPUHistory = []float64{}
			programs[i].MemoryHistory = []uint64{}
			continue
		}

		entry := history[programs[i].Name]
		if entry.pid != process.PID {
			entry = usageHistory{pid: process.PID}
		}
		entry.cpu = appendCapped(entry.cpu, process.CPUPercent)
		entry.memory = appendCapped(entry.memory, process.MemoryBytes)
		next[programs[i].Name] = entry

		// Clone so later appends never alias a published snapshot.
		programs[i].CPUHistory = slices.Clone(entry.cpu)
		programs[i].MemoryHistory = slices.Clone(entry.memory)
	}
	return next
}

// appendCapped appends value and keeps only the last historyLength values.
func appendCapped[T any](values []T, value T) []T {
	values = append(values, value)
	if len(values) > historyLength {
		return slices.Clone(values[len(values)-historyLength:])
	}
	return values
}

// attachHistory copies the stored history onto programs without adding a sample.
func attachHistory(history map[string]usageHistory, programs []Program) {
	for i := range programs {
		entry, ok := history[programs[i].Name]
		process := programs[i].Process
		if !ok || process == nil || !process.Sampled || entry.pid != process.PID {
			programs[i].CPUHistory = []float64{}
			programs[i].MemoryHistory = []uint64{}
			continue
		}
		programs[i].CPUHistory = slices.Clone(entry.cpu)
		programs[i].MemoryHistory = slices.Clone(entry.memory)
	}
}
