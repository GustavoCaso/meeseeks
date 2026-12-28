package program

import (
	"cmp"
	"os"
	"slices"
	"sync"
	"time"
)

const (
	// metricsFirstSample is how long after launch resource usage is first read,
	// so short runs are never sampled and long ones report usage quickly.
	metricsFirstSample = 250 * time.Millisecond
	// metricsInterval is how often resource usage is read after that.
	metricsInterval = 3 * time.Second
	// metricsBaselineMisses is how many samples in a row may miss a process
	// before its CPU baseline is dropped. A single read can fail while the
	// process lives on, and keeping the baseline stops its CPU being counted
	// twice when it is read again.
	metricsBaselineMisses = 5
)

// Metrics describes a program's running process and how its previous one ended.
type Metrics struct {
	// Process describes the running process. It is nil when nothing is running.
	Process *ProcessMetrics `json:"process,omitempty"`
	// LastExit describes the last completed process. It is nil until one
	// completes, and after a launch that failed to start a process.
	LastExit *ExitMetrics `json:"last_exit,omitempty"`
}

// ProcessMetrics describes a running process.
type ProcessMetrics struct {
	PID       int           `json:"pid"`
	StartedAt time.Time     `json:"started_at"`
	Uptime    time.Duration `json:"uptime_ns"`
	// Usage is nil until the first sample, and on platforms other than Linux,
	// macOS and Windows.
	Usage *ResourceUsage `json:"usage,omitempty"`
}

// ResourceUsage is the latest sample of a program's resources. It is summed
// over the program's process group, or its Job Object on Windows, so memory
// shared between those processes is counted once for each.
type ResourceUsage struct {
	// CPUPercent is the CPU used since the previous sample, where 100 is one
	// fully used core.
	CPUPercent float64 `json:"cpu_percent"`
	// CPUTime is the total CPU time seen so far. Time used by a child between
	// its last sample and its exit is not included.
	CPUTime         time.Duration `json:"cpu_time_ns"`
	MemoryBytes     uint64        `json:"memory_bytes"`
	PeakMemoryBytes uint64        `json:"peak_memory_bytes"`
	Threads         int           `json:"threads"`
	// Processes lists the live processes by PID. ParentPID links them into a
	// hierarchy. A process whose parent exited, or is outside the group, has a
	// ParentPID that is not listed.
	Processes []ProcessUsage `json:"processes"`
}

// ProcessUsage is the resource usage of one process of a program.
type ProcessUsage struct {
	PID       int `json:"pid"`
	ParentPID int `json:"parent_pid"`
	// Name is the executable name. Linux and macOS shorten long names.
	Name string `json:"name"`
	// CPUPercent is the CPU used since the previous sample, where 100 is one
	// fully used core.
	CPUPercent  float64 `json:"cpu_percent"`
	MemoryBytes uint64  `json:"memory_bytes"`
	Threads     int     `json:"threads"`
}

// ExitMetrics describes a completed process.
type ExitMetrics struct {
	// ExitCode is -1 if the process was terminated by a signal (Unix only). On
	// Windows a stopped process reports its exit status instead; check the run
	// state (StateCancelled) to tell portably whether a failed run was
	// terminated.
	ExitCode  int           `json:"exit_code"`
	StartedAt time.Time     `json:"started_at"`
	Duration  time.Duration `json:"duration_ns"`
	// CPUTime is reported by the operating system. It covers the process and, on
	// Unix, the children it waited for.
	CPUTime time.Duration `json:"cpu_time_ns"`
	// PeakMemoryBytes is the highest sampled memory. It is zero if the process
	// exited before it was sampled.
	PeakMemoryBytes uint64 `json:"peak_memory_bytes,omitempty"`
	// PeakProcesses and PeakThreads are the most processes and threads seen in
	// one sample. They are zero if the process exited before it was sampled.
	PeakProcesses int `json:"peak_processes,omitempty"`
	PeakThreads   int `json:"peak_threads,omitempty"`
}

// processSample is the resource usage of one process at one moment.
type processSample struct {
	pid  int
	ppid int
	name string
	// startTime identifies the process together with its PID, so a reused PID
	// is not mistaken for the process that had it before. Its unit depends on
	// the platform.
	startTime uint64
	cpuTime   time.Duration
	memory    uint64
	threads   int
}

// cpuBaseline is the CPU time of a process when it was last read.
type cpuBaseline struct {
	startTime uint64
	cpuTime   time.Duration
	// misses counts the samples since the process was last read.
	misses int
}

// runMetrics accumulates the samples of one run.
type runMetrics struct {
	pid       int
	startedAt time.Time
	sampledAt time.Time
	// exitedAt is when the leader exited. The run is over, but it stays
	// current until the leader is reaped and its exit status is known.
	exitedAt  time.Time
	baselines map[int]cpuBaseline // by PID
	usage     *ResourceUsage
	// peakProcesses and peakThreads are the most seen in one sample.
	peakProcesses int
	peakThreads   int
}

// metricsRecorder keeps the metrics of a program across its runs.
type metricsRecorder struct {
	mu       sync.Mutex
	run      *runMetrics
	lastExit *ExitMetrics
}

// started begins a run. Samples are recorded against the returned value.
func (m *metricsRecorder) started(pid int, now time.Time) *runMetrics {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.run = &runMetrics{pid: pid, startedAt: now, sampledAt: now}
	return m.run
}

// startFailed records that a launch created no process, so the exit of an
// earlier run is not mistaken for its result.
func (m *metricsRecorder) startFailed() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.run = nil
	m.lastExit = nil
}

// leaderExited records when the leader exited, so the run stops being reported
// as running while its descendants finish and the duration excludes that time.
func (m *metricsRecorder) leaderExited(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.run != nil && m.run.exitedAt.IsZero() {
		m.run.exitedAt = now
	}
}

// exited ends the current run. state is nil if the process was not reaped. The
// duration ends at now unless leaderExited recorded an earlier time.
func (m *metricsRecorder) exited(state *os.ProcessState, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()

	run := m.run
	m.run = nil
	m.lastExit = nil
	if run == nil || state == nil {
		return
	}

	end := now
	if !run.exitedAt.IsZero() {
		end = run.exitedAt
	}
	m.lastExit = &ExitMetrics{
		ExitCode:      state.ExitCode(),
		StartedAt:     run.startedAt.Round(0),
		Duration:      end.Sub(run.startedAt),
		CPUTime:       state.UserTime() + state.SystemTime(),
		PeakProcesses: run.peakProcesses,
		PeakThreads:   run.peakThreads,
	}
	if run.usage != nil {
		m.lastExit.PeakMemoryBytes = run.usage.PeakMemoryBytes
	}
}

// sampled adds a sample to run, unless that run has already ended.
func (m *metricsRecorder) sampled(run *runMetrics, samples []processSample, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.run != run || !run.exitedAt.IsZero() || len(samples) == 0 {
		return
	}

	usage := ResourceUsage{Processes: make([]ProcessUsage, 0, len(samples))}
	if run.usage != nil {
		usage.CPUTime = run.usage.CPUTime
		usage.PeakMemoryBytes = run.usage.PeakMemoryBytes
	}

	elapsed := now.Sub(run.sampledAt)
	var used time.Duration
	baselines := make(map[int]cpuBaseline, len(samples))
	for _, sample := range samples {
		var previous time.Duration
		if baseline, ok := run.baselines[sample.pid]; ok && baseline.startTime == sample.startTime {
			previous = min(baseline.cpuTime, sample.cpuTime)
		}
		processUsed := sample.cpuTime - previous
		used += processUsed
		baselines[sample.pid] = cpuBaseline{startTime: sample.startTime, cpuTime: sample.cpuTime}
		usage.MemoryBytes += sample.memory
		usage.Threads += sample.threads
		usage.Processes = append(usage.Processes, ProcessUsage{
			PID:         sample.pid,
			ParentPID:   sample.ppid,
			Name:        sample.name,
			CPUPercent:  cpuPercent(processUsed, elapsed),
			MemoryBytes: sample.memory,
			Threads:     sample.threads,
		})
	}
	slices.SortFunc(usage.Processes, func(a, b ProcessUsage) int {
		return cmp.Compare(a.PID, b.PID)
	})

	// A process missing from this sample may only have failed to be read.
	for pid, baseline := range run.baselines {
		if _, sampled := baselines[pid]; sampled || baseline.misses >= metricsBaselineMisses {
			continue
		}
		baseline.misses++
		baselines[pid] = baseline
	}

	usage.CPUTime += used
	usage.PeakMemoryBytes = max(usage.PeakMemoryBytes, usage.MemoryBytes)
	usage.CPUPercent = cpuPercent(used, elapsed)

	run.usage = &usage
	run.peakProcesses = max(run.peakProcesses, len(usage.Processes))
	run.peakThreads = max(run.peakThreads, usage.Threads)
	run.baselines = baselines
	run.sampledAt = now
}

func cpuPercent(used, elapsed time.Duration) float64 {
	if elapsed <= 0 {
		return 0
	}
	return 100 * used.Seconds() / elapsed.Seconds()
}

func (m *metricsRecorder) metrics(now time.Time) Metrics {
	m.mu.Lock()
	defer m.mu.Unlock()

	var metrics Metrics
	if m.lastExit != nil {
		lastExit := *m.lastExit
		metrics.LastExit = &lastExit
	}
	if m.run == nil || !m.run.exitedAt.IsZero() {
		return metrics
	}

	metrics.Process = &ProcessMetrics{
		PID:       m.run.pid,
		StartedAt: m.run.startedAt.Round(0),
		// The monotonic clock can stop while the computer sleeps.
		Uptime: max(0, now.Round(0).Sub(m.run.startedAt.Round(0))),
	}
	if m.run.usage != nil {
		usage := *m.run.usage
		usage.Processes = slices.Clone(usage.Processes)
		metrics.Process.Usage = &usage
	}
	return metrics
}

// sampleUntilExit records the group's resource usage until its leader exits.
func (m *metricsRecorder) sampleUntilExit(run *runMetrics, group *processGroup) {
	timer := time.NewTimer(metricsFirstSample)
	defer timer.Stop()

	for {
		select {
		case <-group.finished:
			return
		case <-timer.C:
		}

		// A failed read leaves the previous sample in place until the next one.
		if samples, err := group.sample(); err == nil {
			m.sampled(run, samples, time.Now())
		}
		timer.Reset(metricsInterval)
	}
}
