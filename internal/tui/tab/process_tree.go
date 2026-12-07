package tab

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"github.com/GustavoCaso/meeseeks/internal/format"
	"github.com/GustavoCaso/meeseeks/internal/tui/styles"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// processTreeHeaderHeight is the blank line and the column titles above a tree.
const processTreeHeaderHeight = 2

// processTreeRow is a process with the branches drawn before its name.
type processTreeRow struct {
	process  program.ProcessUsage
	branches string
}

// processTreeRows orders processes so each follows its parent. The leader comes
// first. A process whose parent is not listed starts its own tree.
func processTreeRows(processes []program.ProcessUsage, leaderPID int) []processTreeRow {
	listed := make(map[int]bool, len(processes))
	children := make(map[int][]program.ProcessUsage)
	for _, process := range processes {
		listed[process.PID] = true
		children[process.ParentPID] = append(children[process.ParentPID], process)
	}

	rows := make([]processTreeRow, 0, len(processes))
	visited := make(map[int]bool, len(processes))

	var visit func(process program.ProcessUsage, branches, indent string)
	visit = func(process program.ProcessUsage, branches, indent string) {
		visited[process.PID] = true
		rows = append(rows, processTreeRow{process: process, branches: branches})

		// Windows can report a reused PID as a parent, which can form a cycle.
		pending := slices.DeleteFunc(slices.Clone(children[process.PID]),
			func(child program.ProcessUsage) bool { return visited[child.PID] })
		for i, child := range pending {
			if i == len(pending)-1 {
				visit(child, indent+"└─ ", indent+"   ")
			} else {
				visit(child, indent+"├─ ", indent+"│  ")
			}
		}
	}

	roots := slices.Clone(processes)
	slices.SortStableFunc(roots, func(a, b program.ProcessUsage) int {
		return cmp.Compare(rootRank(a, leaderPID, listed), rootRank(b, leaderPID, listed))
	})
	for _, process := range roots {
		if !visited[process.PID] {
			visit(process, "", "")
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

// renderProcessTree shows a program's process hierarchy in at most maxLines
// lines, or nothing if there is no room for a process. When the rows do not
// fit, it shows them from offset onwards, and marks the rows hidden above and
// below. It returns the clamped offset and the largest useful one.
func renderProcessTree(
	processes []program.ProcessUsage,
	leaderPID, width, maxLines, offset int,
) (string, int, int) {
	maxRows := maxLines - processTreeHeaderHeight
	if len(processes) == 0 || maxRows < 1 {
		return "", 0, 0
	}

	rows := processTreeRows(processes, leaderPID)
	view := visibleRows(len(rows), maxRows, offset)

	// The name comes last, so a narrow panel cuts it rather than the numbers.
	line := lipgloss.NewStyle().MaxWidth(width)
	var b strings.Builder

	b.WriteString("\n")
	header := fmt.Sprintf("  %7s  %7s  %9s  %s", "PID", "CPU", "MEMORY", "PROCESS")
	b.WriteString(line.Render(styles.IdleStyle.Render(header)))
	b.WriteString("\n")

	if view.markAbove {
		b.WriteString(line.Render(styles.IdleStyle.Render(fmt.Sprintf("  … %d above", view.start))))
		b.WriteString("\n")
	}
	for _, row := range rows[view.start:view.end] {
		b.WriteString(line.Render(fmt.Sprintf("  %7d  %7s  %9s  %s%s",
			row.process.PID,
			format.Percent(row.process.CPUPercent),
			format.Bytes(row.process.MemoryBytes),
			row.branches,
			printable(row.process.Name),
		)))
		b.WriteString("\n")
	}
	if view.markBelow {
		b.WriteString(
			line.Render(styles.IdleStyle.Render(fmt.Sprintf("  … %d more", len(rows)-view.end))),
		)
		b.WriteString("\n")
	}
	return b.String(), view.start, view.maxOffset
}

// rowWindow is the part of a process tree that fits its lines.
type rowWindow struct {
	start, end int // The rows shown
	maxOffset  int // The largest useful start
	// markAbove and markBelow add a line saying how many rows are hidden there.
	markAbove, markBelow bool
}

// visibleRows picks the rows to show in maxRows lines, starting at offset.
// Hidden rows are marked when there is room for the mark and a row besides.
func visibleRows(total, maxRows, offset int) rowWindow {
	if total <= maxRows {
		return rowWindow{end: total}
	}

	window := rowWindow{maxOffset: total - maxRows}
	if maxRows > 2 {
		// At the end, the mark above takes the place of one row.
		window.maxOffset++
	}
	window.start = min(max(offset, 0), window.maxOffset)

	space := maxRows
	if window.start > 0 && space > 2 {
		window.markAbove = true
		space--
	}
	window.end = min(total, window.start+space)
	if window.end < total && space > 1 {
		window.markBelow = true
		window.end--
	}
	return window
}

// printable replaces control characters, because a process chooses its own name
// and could otherwise write escape sequences to the terminal.
func printable(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, name)
}
