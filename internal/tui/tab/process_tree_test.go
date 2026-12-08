package tab

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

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

	if got, _, _ := renderProcessTree(processes, 10, 80, 2, 0); got != "" {
		t.Errorf("expected nothing without room, got %q", got)
	}

	full, _, maxScroll := renderProcessTree(processes, 10, 80, 6, 0)
	if maxScroll != 0 {
		t.Errorf("expected no scrolling when every row fits, got %d", maxScroll)
	}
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

	clipped, _, _ := renderProcessTree(processes, 10, 80, 5, 0)
	if strings.Count(clipped, "\n") != 5 || !strings.Contains(clipped, "… 2 more") {
		t.Errorf("unexpected clipped tree:\n%s", clipped)
	}
}

func TestVisibleRows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                   string
		total, maxRows, offset int
		expected               rowWindow
	}{
		{"fits", 3, 5, 2, rowWindow{end: 3}},
		{"top", 10, 4, 0, rowWindow{end: 3, maxOffset: 7, markBelow: true}},
		{
			"middle",
			10,
			4,
			3,
			rowWindow{start: 3, end: 5, maxOffset: 7, markAbove: true, markBelow: true},
		},
		{"end", 10, 4, 7, rowWindow{start: 7, end: 10, maxOffset: 7, markAbove: true}},
		{"past the end", 10, 4, 50, rowWindow{start: 7, end: 10, maxOffset: 7, markAbove: true}},
		{"negative", 10, 4, -1, rowWindow{end: 3, maxOffset: 7, markBelow: true}},
		{"two lines", 10, 2, 4, rowWindow{start: 4, end: 5, maxOffset: 8, markBelow: true}},
		{"one line", 10, 1, 4, rowWindow{start: 4, end: 5, maxOffset: 9}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			window := visibleRows(tt.total, tt.maxRows, tt.offset)
			if window != tt.expected {
				t.Errorf("expected %+v, got %+v", tt.expected, window)
			}
			lines := window.end - window.start
			if window.markAbove {
				lines++
			}
			if window.markBelow {
				lines++
			}
			if lines > tt.maxRows {
				t.Errorf("%d lines do not fit in %d", lines, tt.maxRows)
			}
		})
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

func TestPrograms_ScrollProcesses(t *testing.T) {
	t.Parallel()

	var processes []program.ProcessUsage
	for pid := 10; pid < 40; pid++ {
		processes = append(
			processes,
			program.ProcessUsage{PID: pid, ParentPID: 10, Name: fmt.Sprintf("worker-%d", pid)},
		)
	}
	tab := detailsTab(t, processes)
	tab.SetSize(100, 30)
	down := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")}
	up := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")}

	view := tab.View()
	if strings.Contains(view, "above") || !strings.Contains(view, "worker-11") {
		t.Fatalf("expected the tree to start at the top, got:\n%s", view)
	}

	tab.Update(down)
	tab.Update(down)
	view = tab.View()
	if !strings.Contains(view, "… 2 above") || strings.Contains(view, "worker-11") {
		t.Errorf("expected two rows scrolled away, got:\n%s", view)
	}

	// Scrolling stops at the last row.
	for range 100 {
		tab.Update(down)
		if got := lipgloss.Height(tab.View()); got > 30 {
			t.Fatalf("expected at most 30 lines, got %d", got)
		}
	}
	if view = tab.View(); !strings.Contains(view, "worker-39") || strings.Contains(view, "more") {
		t.Errorf("expected the last row, got:\n%s", view)
	}

	tab.Update(up)
	if view = tab.View(); strings.Contains(view, "worker-39") {
		t.Errorf("expected one row back up, got:\n%s", view)
	}

	// Another program starts at the top.
	tab.statistics["db"] = tab.statistics["web"]
	tab.programs = []string{"db", "web"}
	tab.selected = 1
	tab.Update(tea.KeyMsg{Type: tea.KeyUp})
	if view = tab.View(); strings.Contains(view, "above") {
		t.Errorf("expected the next program to start at the top, got:\n%s", view)
	}
}
