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
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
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

// renderProcessView shows a program's process hierarchy in the whole panel.
func renderProcessView(stats meeseeks.Statistics, width, height int) string {
	title := styles.TitleStyle.MaxWidth(width).Render("PROCESSES: " + stats.ProgramName)

	process := stats.Metrics.Process
	if process == nil {
		return title + "\n\n" + styles.IdleStyle.Render("  Not running")
	}
	if process.Usage == nil {
		return title + "\n\n" + styles.IdleStyle.Render("  Not sampled yet")
	}

	tree := renderProcessTree(
		process.Usage.Processes,
		process.PID,
		width,
		height-lipgloss.Height(title),
	)
	return title + "\n" + strings.TrimSuffix(tree, "\n")
}

// renderProcessTree shows a program's process hierarchy in at most maxLines
// lines, or nothing if there is no room for a process.
func renderProcessTree(
	processes []program.ProcessUsage,
	leaderPID, width, maxLines int,
) string {
	maxRows := maxLines - processTreeHeaderHeight
	if len(processes) == 0 || maxRows < 1 {
		return ""
	}

	rows := processTreeRows(processes, leaderPID)
	hidden := 0
	if len(rows) > maxRows {
		// The last line says how many are hidden.
		hidden = len(rows) - maxRows + 1
		rows = rows[:len(rows)-hidden]
	}

	// The name comes last, so a narrow panel cuts it rather than the numbers.
	line := lipgloss.NewStyle().MaxWidth(width)
	var b strings.Builder

	b.WriteString("\n")
	header := fmt.Sprintf("  %7s  %7s  %9s  %s", "PID", "CPU", "MEMORY", "PROCESS")
	b.WriteString(line.Render(styles.IdleStyle.Render(header)))
	b.WriteString("\n")

	for _, row := range rows {
		b.WriteString(line.Render(fmt.Sprintf("  %7d  %7s  %9s  %s%s",
			row.process.PID,
			format.Percent(row.process.CPUPercent),
			format.Bytes(row.process.MemoryBytes),
			row.branches,
			printable(row.process.Name),
		)))
		b.WriteString("\n")
	}
	if hidden > 0 {
		b.WriteString(line.Render(styles.IdleStyle.Render(fmt.Sprintf("  … %d more", hidden))))
		b.WriteString("\n")
	}
	return b.String()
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
