package tab

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

func treeLines(processes []program.ProcessUsage, leaderPID int) string {
	var lines []string
	for _, row := range processTreeRows(processes, leaderPID) {
		lines = append(lines, row.branches+row.process.Name)
	}
	return strings.Join(lines, "\n")
}

func TestProcessTreeRows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		processes []program.ProcessUsage
		expected  string
	}{
		{
			name: "nested children",
			processes: []program.ProcessUsage{
				{PID: 10, ParentPID: 1, Name: "leader"},
				{PID: 11, ParentPID: 10, Name: "first"},
				{PID: 12, ParentPID: 11, Name: "grandchild"},
				{PID: 13, ParentPID: 10, Name: "second"},
			},
			expected: "leader\n├─ first\n│  └─ grandchild\n└─ second",
		},
		{
			name: "reparented process follows the leader's tree",
			processes: []program.ProcessUsage{
				{PID: 8, ParentPID: 1, Name: "orphan"},
				{PID: 9, ParentPID: 8, Name: "orphan child"},
				{PID: 10, ParentPID: 5, Name: "leader"},
				{PID: 11, ParentPID: 10, Name: "child"},
			},
			expected: "leader\n└─ child\norphan\n└─ orphan child",
		},
		{
			name: "cycle",
			processes: []program.ProcessUsage{
				{PID: 10, ParentPID: 12, Name: "leader"},
				{PID: 12, ParentPID: 10, Name: "child"},
				{PID: 20, ParentPID: 21, Name: "a"},
				{PID: 21, ParentPID: 20, Name: "b"},
				{PID: 30, ParentPID: 30, Name: "self"},
			},
			expected: "leader\n└─ child\na\n└─ b\nself",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := treeLines(tt.processes, 10); got != tt.expected {
				t.Errorf("expected:\n%s\ngot:\n%s", tt.expected, got)
			}
		})
	}
}

func TestRenderProcessTree(t *testing.T) {
	t.Parallel()

	processes := []program.ProcessUsage{
		{PID: 10, Name: "leader", CPUPercent: 12.5, MemoryBytes: 1 << 20},
		{PID: 11, ParentPID: 10, Name: "ev\x1b[2Jil"},
		{PID: 12, ParentPID: 10, Name: strings.Repeat("long", 50)},
		{PID: 13, ParentPID: 10, Name: "last"},
	}

	if got := renderProcessTree(processes, 10, 80, 2); got != "" {
		t.Errorf("expected nothing without room, got %q", got)
	}

	full := renderProcessTree(processes, 10, 80, 6)
	if !strings.Contains(full, "     10    12.5%     1.0 MB  leader\n") ||
		!strings.Contains(full, "└─ last") {
		t.Errorf("unexpected tree:\n%s", full)
	}
	if strings.Contains(full, "\x1b[2J") {
		t.Errorf("expected control characters to be replaced, got %q", full)
	}
	if lipgloss.Width(full) > 80 {
		t.Errorf("tree is %d columns wide", lipgloss.Width(full))
	}

	clipped := renderProcessTree(processes, 10, 80, 5)
	if strings.Count(clipped, "\n") != 5 || !strings.Contains(clipped, "… 2 more") {
		t.Errorf("unexpected clipped tree:\n%s", clipped)
	}
}

func TestPrograms_DetailsFitPanel(t *testing.T) {
	t.Parallel()

	var processes []program.ProcessUsage
	for pid := 10; pid < 60; pid++ {
		processes = append(processes, program.ProcessUsage{PID: pid, ParentPID: 10, Name: "worker"})
	}
	tab := detailsTab(t, processes)

	for height := 20; height < 40; height++ {
		tab.SetSize(100, height)
		view := tab.View()
		if got := lipgloss.Height(view); got > height {
			t.Errorf("expected at most %d lines, got %d", height, got)
		}
		if !strings.Contains(view, "Processes:  50") {
			t.Errorf("expected the details at height %d", height)
		}
	}

	// A narrow panel wraps the details, and a short one cannot hold them all.
	for _, size := range []struct{ width, height int }{{60, 30}, {60, 12}, {100, 8}} {
		tab.SetSize(size.width, size.height)
		if got := lipgloss.Height(tab.View()); got > size.height {
			t.Errorf("expected at most %d lines at width %d, got %d", size.height, size.width, got)
		}
	}
}

func TestPrograms_ProcessView(t *testing.T) {
	t.Parallel()

	tab := detailsTab(t, []program.ProcessUsage{
		{PID: 10, Name: "leader"},
		{PID: 11, ParentPID: 10, Name: "child"},
	})
	tab.SetSize(80, 20)

	tab.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	view := tab.View()
	if !strings.Contains(view, "PROCESSES: web") || !strings.Contains(view, "└─ child") {
		t.Errorf("expected the process hierarchy, got:\n%s", view)
	}
	if got := lipgloss.Height(view); got > 20 {
		t.Errorf("expected at most 20 lines, got %d", got)
	}

	tab.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if view = tab.View(); !strings.Contains(view, "DETAILS") {
		t.Errorf("expected the details, got:\n%s", view)
	}

	tab.statistics["web"] = meeseeks.Statistics{ProgramName: "web"}
	tab.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if view = tab.View(); !strings.Contains(view, "Not running") {
		t.Errorf("expected a stopped program to say so, got:\n%s", view)
	}
}
