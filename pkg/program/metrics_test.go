package program

import (
	"context"
	"os/exec"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMetricsRecorder_AccumulatesSamples(t *testing.T) {
	t.Parallel()

	var recorder metricsRecorder
	start := time.Now()
	run := recorder.started(10, start)

	recorder.sampled(run, []processSample{
		{pid: 11, ppid: 10, name: "child", cpuTime: time.Second, memory: 300, threads: 1},
		{pid: 10, cpuTime: time.Second, memory: 100, threads: 2},
	}, start.Add(2*time.Second))

	usage := recorder.metrics(start).Process.Usage
	expected := ResourceUsage{
		CPUPercent:      100,
		CPUTime:         2 * time.Second,
		MemoryBytes:     400,
		PeakMemoryBytes: 400,
		Threads:         3,
		Processes: []ProcessUsage{
			{PID: 10, CPUPercent: 50, MemoryBytes: 100, Threads: 2},
			{PID: 11, ParentPID: 10, Name: "child", CPUPercent: 50, MemoryBytes: 300, Threads: 1},
		},
	}
	if !reflect.DeepEqual(*usage, expected) {
		t.Fatalf("expected %+v, got %+v", expected, *usage)
	}

	// Process 11 exited and 12 is new.
	recorder.sampled(run, []processSample{
		{pid: 10, cpuTime: 2 * time.Second, memory: 100, threads: 2},
		{pid: 12, cpuTime: time.Second, memory: 50, threads: 1},
	}, start.Add(3*time.Second))

	usage = recorder.metrics(start).Process.Usage
	expected = ResourceUsage{
		CPUPercent:      200,
		CPUTime:         4 * time.Second,
		MemoryBytes:     150,
		PeakMemoryBytes: 400,
		Threads:         3,
		Processes: []ProcessUsage{
			{PID: 10, CPUPercent: 100, MemoryBytes: 100, Threads: 2},
			{PID: 12, CPUPercent: 100, MemoryBytes: 50, Threads: 1},
		},
	}
	if !reflect.DeepEqual(*usage, expected) {
		t.Fatalf("expected %+v, got %+v", expected, *usage)
	}
}

func TestMetricsRecorder_ReusedPIDCountsFromZero(t *testing.T) {
	t.Parallel()

	var recorder metricsRecorder
	start := time.Now()
	run := recorder.started(10, start)

	recorder.sampled(
		run,
		[]processSample{{pid: 11, startTime: 1, cpuTime: time.Second}},
		start.Add(time.Second),
	)
	// The new process has already used more CPU than the old one did.
	recorder.sampled(
		run,
		[]processSample{{pid: 11, startTime: 2, cpuTime: 2 * time.Second}},
		start.Add(3*time.Second),
	)

	usage := recorder.metrics(start).Process.Usage
	if usage.CPUTime != 3*time.Second || usage.CPUPercent != 100 {
		t.Fatalf("unexpected usage %+v", *usage)
	}
}

func TestMetricsRecorder_MissedReadKeepsBaseline(t *testing.T) {
	t.Parallel()

	var recorder metricsRecorder
	start := time.Now()
	run := recorder.started(10, start)

	child := processSample{pid: 11, startTime: 1, cpuTime: 5 * time.Second}
	leader := processSample{pid: 10, startTime: 1}
	recorder.sampled(run, []processSample{leader, child}, start.Add(time.Second))
	// The child could not be read this time.
	recorder.sampled(run, []processSample{leader}, start.Add(2*time.Second))
	child.cpuTime = 6 * time.Second
	recorder.sampled(run, []processSample{leader, child}, start.Add(3*time.Second))

	usage := recorder.metrics(start).Process.Usage
	if usage.CPUTime != 6*time.Second {
		t.Fatalf("expected 6s of CPU, got %+v", *usage)
	}

	// A process missing from enough samples has exited, so it is forgotten.
	for i := range metricsBaselineMisses + 1 {
		recorder.sampled(run, []processSample{leader}, start.Add(time.Duration(4+i)*time.Second))
	}
	if _, kept := run.baselines[child.pid]; kept {
		t.Fatalf("expected the baseline of an exited process to be dropped")
	}
}

func TestMetricsRecorder_DurationEndsAtLeaderExit(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(context.Background(), "sh", "-c", "exit 0")
	if err := cmd.Run(); err != nil {
		t.Fatalf("unexpected error running sh: %v", err)
	}
	state := cmd.ProcessState

	var recorder metricsRecorder
	start := time.Now()
	recorder.started(10, start)
	recorder.leaderExited(start.Add(time.Second))

	if process := recorder.metrics(start.Add(2 * time.Second)).Process; process != nil {
		t.Fatalf("expected no running process after the leader exited, got %+v", *process)
	}

	recorder.exited(state, start.Add(5*time.Second))
	if exit := recorder.metrics(start).LastExit; exit == nil || exit.Duration != time.Second {
		t.Fatalf("expected a 1s run, got %+v", exit)
	}
}

func TestMetricsRecorder_ExitKeepsPeaks(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(context.Background(), "sh", "-c", "exit 0")
	if err := cmd.Run(); err != nil {
		t.Fatalf("unexpected error running sh: %v", err)
	}

	var recorder metricsRecorder
	start := time.Now()
	run := recorder.started(10, start)
	recorder.sampled(run, []processSample{
		{pid: 10, threads: 2, memory: 100},
		{pid: 11, threads: 3, memory: 200},
	}, start.Add(time.Second))
	recorder.sampled(
		run,
		[]processSample{{pid: 10, threads: 1, memory: 50}},
		start.Add(2*time.Second),
	)
	recorder.exited(cmd.ProcessState, start.Add(3*time.Second))

	exit := recorder.metrics(start).LastExit
	if exit == nil {
		t.Fatal("expected exit metrics")
	}
	if !exit.StartedAt.Equal(start) || exit.PeakProcesses != 2 || exit.PeakThreads != 5 ||
		exit.PeakMemoryBytes != 300 {
		t.Fatalf("unexpected exit metrics %+v", *exit)
	}
}

func TestMetricsRecorder_IgnoresSampleOfEndedRun(t *testing.T) {
	t.Parallel()

	var recorder metricsRecorder
	now := time.Now()
	ended := recorder.started(10, now)
	recorder.exited(nil, now)
	recorder.started(11, now)

	recorder.sampled(ended, []processSample{{pid: 10, memory: 1}}, now.Add(time.Second))

	process := recorder.metrics(now).Process
	if process.PID != 11 || process.Usage != nil {
		t.Fatalf("unexpected process metrics %+v", *process)
	}
}

func TestProgram_Metrics(t *testing.T) {
	t.Parallel()

	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skipf("resource usage is not sampled on %s", runtime.GOOS)
	}

	// The shell burns CPU while a child sleeps, so both must be counted.
	prog := New("metrics", "sh", Async(), Args("-c", "sleep 30 & while :; do :; done"))
	if metrics := prog.Metrics(); metrics.Process != nil || metrics.LastExit != nil {
		t.Fatalf("expected no metrics before the first run, got %+v", metrics)
	}

	done, err := prog.Start(context.Background())
	if err != nil {
		t.Fatalf("unexpected error starting program: %v", err)
	}
	t.Cleanup(func() { _ = prog.Shutdown(5 * time.Second) })

	var usage *ResourceUsage
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		process := prog.Metrics().Process
		if process == nil || process.PID <= 0 {
			t.Fatalf("expected a running process, got %+v", process)
		}
		usage = process.Usage
		if usage != nil && len(usage.Processes) >= 2 && usage.CPUPercent > 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if usage == nil {
		t.Fatal("resource usage was never sampled")
	}
	if len(usage.Processes) < 2 || usage.Threads < len(usage.Processes) {
		t.Errorf("expected the child to be counted, got %+v", *usage)
	}
	leader := prog.Metrics().Process.PID
	if !slices.ContainsFunc(usage.Processes, func(p ProcessUsage) bool {
		// msys starts sleep through a process that has exited by now, so on
		// Windows its parent is not the shell.
		linked := p.ParentPID == leader || runtime.GOOS == "windows"
		return linked && strings.Contains(p.Name, "sleep")
	}) {
		t.Errorf("expected a sleep child of %d, got %+v", leader, usage.Processes)
	}
	if usage.CPUPercent <= 1 || usage.CPUTime <= 0 {
		t.Errorf("expected CPU usage, got %+v", *usage)
	}
	if usage.MemoryBytes < 100*1024 || usage.PeakMemoryBytes < usage.MemoryBytes {
		t.Errorf("implausible memory usage %+v", *usage)
	}

	if err = prog.Shutdown(5 * time.Second); err != nil {
		t.Fatalf("unexpected error stopping program: %v", err)
	}
	<-done

	metrics := prog.Metrics()
	if metrics.Process != nil {
		t.Errorf("expected no process after exit, got %+v", *metrics.Process)
	}
	exit := metrics.LastExit
	if exit == nil {
		t.Fatal("expected exit metrics")
	}
	if exit.ExitCode == 0 || exit.Duration <= 0 || exit.PeakMemoryBytes == 0 {
		t.Errorf("unexpected exit metrics %+v", *exit)
	}
}

func TestProgram_Metrics_ExitCode(t *testing.T) {
	t.Parallel()

	prog := New("exit", "sh", Args("-c", "exit 3"))
	done, err := prog.Start(context.Background())
	if err != nil {
		t.Fatalf("unexpected error starting program: %v", err)
	}
	<-done

	exit := prog.Metrics().LastExit
	if exit == nil || exit.ExitCode != 3 {
		t.Fatalf("expected exit code 3, got %+v", exit)
	}
}

func TestProgram_Metrics_FailedStart(t *testing.T) {
	t.Parallel()

	prog := New("missing", "meeseeks-command-that-does-not-exist")
	if _, err := prog.Start(context.Background()); err == nil {
		t.Fatal("expected an error starting a missing command")
	}

	if metrics := prog.Metrics(); metrics.Process != nil || metrics.LastExit != nil {
		t.Fatalf("expected no metrics, got %+v", metrics)
	}
}
