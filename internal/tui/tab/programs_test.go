package tab

import (
	"strings"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/tui/messages"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

func TestRenderMetrics(t *testing.T) {
	t.Parallel()

	if got := renderMetrics(program.Metrics{}); got != "" {
		t.Errorf("expected nothing without metrics, got %q", got)
	}

	got := renderMetrics(program.Metrics{
		LastExit: &program.ExitMetrics{ExitCode: 2, Duration: 3 * time.Second},
		Process: &program.ProcessMetrics{
			PID:    42,
			Uptime: time.Minute,
			Usage: &program.ResourceUsage{
				CPUPercent:      12.5,
				CPUTime:         2 * time.Second,
				MemoryBytes:     1 << 20,
				PeakMemoryBytes: 2 << 20,
				Threads:         5,
				Processes:       []program.ProcessUsage{{PID: 42}, {PID: 43, ParentPID: 42}},
			},
		},
	})
	expected := "  Last Exit:  code 2 after 3s (cpu 0s)\n" +
		"\n" +
		"  PID:        42 (up 1m0s)\n" +
		"  CPU:        12.5% (total 2s)\n" +
		"  Memory:     1.0 MB (peak 2.0 MB)\n" +
		"  Processes:  2 (threads 5)\n"
	if got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}

func TestRenderMetrics_Stopped(t *testing.T) {
	t.Parallel()

	got := renderMetrics(program.Metrics{LastExit: &program.ExitMetrics{
		ExitCode:        1,
		StartedAt:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local),
		Duration:        4 * time.Second,
		CPUTime:         time.Second,
		PeakMemoryBytes: 3 << 20,
		PeakProcesses:   2,
		PeakThreads:     6,
	}})
	expected := "\n" +
		"  Last Exit:  code 1\n" +
		"  Started:    2026-01-02 03:04:05\n" +
		"  Ended:      2026-01-02 03:04:09\n" +
		"  Duration:   4s\n" +
		"  CPU:        1s (average 25.0%)\n" +
		"  Memory:     peak 3.0 MB\n" +
		"  Processes:  peak 2 (threads 6)\n"
	if got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}

	// A run too short to sample has no peaks.
	got = renderMetrics(
		program.Metrics{LastExit: &program.ExitMetrics{Duration: 10 * time.Millisecond}},
	)
	if strings.Contains(got, "Memory") || strings.Contains(got, "Processes") ||
		strings.Contains(got, "Started") {
		t.Errorf("expected unsampled values left out, got %q", got)
	}
}

// detailsTab returns a tab showing one scheduled, running program, with every
// detail line present.
func detailsTab(t *testing.T, processes []program.ProcessUsage) *Programs {
	t.Helper()

	tab, ok := NewPrograms(nil).(*Programs)
	if !ok {
		t.Fatal("unexpected tab type")
	}
	tab.Update(messages.StatusUpdateMsg{
		Statistics: map[string]meeseeks.Statistics{
			"web": {
				ProgramName: "web",
				State:       "running",
				Interval:    "1m0s",
				LastRunAt:   "2026-01-02 03:04:05",
				NextRunAt:   "2026-01-02 03:05:05",
				Metrics: program.Metrics{
					LastExit: &program.ExitMetrics{ExitCode: 0, Duration: time.Second},
					Process: &program.ProcessMetrics{
						PID:   10,
						Usage: &program.ResourceUsage{Processes: processes},
					},
				},
			},
		},
	})
	return tab
}

func TestProgramsView_ShowsADashForAProgramThatNeverRan(t *testing.T) {
	t.Parallel()

	tab, ok := NewPrograms(nil).(*Programs)
	if !ok {
		t.Fatal("unexpected tab type")
	}
	tab.Update(messages.StatusUpdateMsg{
		Statistics: map[string]meeseeks.Statistics{
			"job": {ProgramName: "job", State: "not started"},
		},
	})
	tab.SetSize(100, 40)
	if view := tab.View(); !strings.Contains(view, "Last Run:   -") {
		t.Fatalf("expected a dash for the last run, got:\n%s", view)
	}
}
