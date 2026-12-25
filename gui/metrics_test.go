package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

func TestDecodeProgramsBuildsMetricViews(t *testing.T) {
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	programs, err := decodePrograms(map[string]any{
		"web": map[string]any{
			"program_name": "web", "state": "running", "last_run_at": "2026-01-02 03:04:05",
			"metrics": map[string]any{
				"process": map[string]any{
					"pid":        42,
					"started_at": started.Format(time.RFC3339),
					"usage": map[string]any{
						"cpu_percent": 12.5, "cpu_time_ns": 3 * int64(time.Second),
						"memory_bytes": 1048576, "peak_memory_bytes": 2097152, "threads": 3,
						"processes": []any{
							map[string]any{
								"pid":          42,
								"parent_pid":   1,
								"name":         "sh",
								"cpu_percent":  10.0,
								"memory_bytes": 1048576,
								"threads":      1,
							},
							map[string]any{
								"pid":          43,
								"parent_pid":   42,
								"name":         "sleep",
								"cpu_percent":  2.5,
								"memory_bytes": 0,
								"threads":      2,
							},
						},
					},
				},
				"last_exit": map[string]any{
					"exit_code":   1,
					"started_at":  started.Format(time.RFC3339),
					"duration_ns": 2 * int64(time.Second),
					"cpu_time_ns": 500 * int64(
						time.Millisecond,
					),
					"peak_memory_bytes": 4096,
					"peak_processes":    2,
					"peak_threads":      5,
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	process := programs[0].Process
	if process == nil || !process.Sampled || process.PID != 42 ||
		process.CPU != "12.5%" || process.CPUPercent != 12.5 || process.CPUTime != "3s" ||
		process.Memory != "1.0 MB" || process.MemoryBytes != 1048576 || process.PeakMemory != "2.0 MB" ||
		process.Threads != 3 {
		t.Fatalf("unexpected process view: %+v", process)
	}
	wantRows := []ProcessRow{
		{PID: 42, Name: "sh", Depth: 0, CPU: "10.0%", Memory: "1.0 MB", Threads: 1},
		{PID: 43, Name: "sleep", Depth: 1, CPU: "2.5%", Memory: "0 B", Threads: 2},
	}
	if !reflect.DeepEqual(process.Processes, wantRows) {
		t.Fatalf("rows = %+v, want %+v", process.Processes, wantRows)
	}
	exit := programs[0].LastExit
	if exit == nil || exit.ExitCode != 1 || exit.Duration != "2s" || exit.CPUTime != "500ms" ||
		exit.AverageCPU != "25.0%" || exit.PeakMemory != "4.0 KB" || exit.PeakProcesses != 2 ||
		exit.PeakThreads != 5 || exit.StartedAt != "2026-01-02T03:04:05Z" || exit.EndedAt != "2026-01-02T03:04:07Z" {
		t.Fatalf("unexpected exit view: %+v", exit)
	}
}

func TestDecodeProgramsClearsNeverRunTimes(t *testing.T) {
	programs, err := decodePrograms(map[string]any{
		"api": map[string]any{"state": "not started", "interval": "30s",
			"last_run_at": "0001-01-01 00:00:00", "next_run": "0001-01-01 00:00:30"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := programs[0]
	if got.LastRunAt != "" || got.NextRunAt != "" || got.Process != nil || got.LastExit != nil {
		t.Fatalf("unexpected program: %+v", got)
	}
}

func TestDecodeProgramsShowsRunsFromBeforeARestart(t *testing.T) {
	programs, err := decodePrograms(map[string]any{
		"job": map[string]any{
			"state": "not started", "interval": "24h0m0s", "successful_runs": 7,
			"last_run_at": "2026-01-02 03:04:05",
			"metrics":     map[string]any{"last_exit": map[string]any{"exit_code": 0}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := programs[0]
	if got.Successful != 7 || got.LastRunAt == "" || got.NextRunAt != "" || got.LastExit == nil {
		t.Fatalf("unexpected program: %+v", got)
	}
}

func TestProcessViewWithoutSample(t *testing.T) {
	view := processView(&program.ProcessMetrics{PID: 7})
	if view.Sampled || view.CPU != "" || view.Processes == nil || len(view.Processes) != 0 {
		t.Fatalf("unexpected view: %+v", view)
	}
}

func TestProcessRowsOrdersTree(t *testing.T) {
	tests := []struct {
		name      string
		processes []program.ProcessUsage
		leader    int
		want      [][2]int // {PID, Depth}
	}{
		{name: "leader first with depth", leader: 42, processes: []program.ProcessUsage{
			{PID: 50, ParentPID: 42}, {PID: 42, ParentPID: 1}, {PID: 60, ParentPID: 50},
		}, want: [][2]int{{42, 0}, {50, 1}, {60, 2}}},
		{name: "orphan becomes root", leader: 42, processes: []program.ProcessUsage{
			{PID: 70, ParentPID: 99}, {PID: 42, ParentPID: 1},
		}, want: [][2]int{{42, 0}, {70, 0}}},
		{name: "cycle terminates", leader: 99, processes: []program.ProcessUsage{
			{PID: 10, ParentPID: 11}, {PID: 11, ParentPID: 10},
		}, want: [][2]int{{10, 0}, {11, 1}}},
		{name: "self parent", leader: 5, processes: []program.ProcessUsage{
			{PID: 5, ParentPID: 5},
		}, want: [][2]int{{5, 0}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows := processRows(tt.processes, tt.leader)
			got := make([][2]int, len(rows))
			for i, row := range rows {
				got[i] = [2]int{row.PID, row.Depth}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("processRows() = %v, want %v", got, tt.want)
			}
		})
	}
}

func sampled(pid int, cpu float64, memory uint64) Program {
	return Program{
		Name:    "web",
		Process: &ProcessView{PID: pid, Sampled: true, CPUPercent: cpu, MemoryBytes: memory},
	}
}

func TestApplyHistoryAppendsSamples(t *testing.T) {
	history := map[string]usageHistory{}
	first := []Program{sampled(1, 5, 100)}
	history = applyHistory(history, first)
	second := []Program{sampled(1, 7, 200)}
	history = applyHistory(history, second)
	if !reflect.DeepEqual(second[0].CPUHistory, []float64{5, 7}) ||
		!reflect.DeepEqual(second[0].MemoryHistory, []uint64{100, 200}) {
		t.Fatalf("history = %v %v", second[0].CPUHistory, second[0].MemoryHistory)
	}
	if !reflect.DeepEqual(first[0].CPUHistory, []float64{5}) {
		t.Fatalf("earlier snapshot mutated: %v", first[0].CPUHistory)
	}
	if len(history) != 1 {
		t.Fatalf("history has %d entries", len(history))
	}
}

func TestApplyHistoryCapsLength(t *testing.T) {
	history := map[string]usageHistory{}
	var programs []Program
	for i := range 65 {
		programs = []Program{sampled(1, float64(i), uint64(i))}
		history = applyHistory(history, programs)
	}
	got := programs[0].CPUHistory
	if len(got) != historyLength || got[0] != 5 || got[len(got)-1] != 64 {
		t.Fatalf("len=%d first=%v last=%v", len(got), got[0], got[len(got)-1])
	}
}

func TestApplyHistoryResetsOnNewPID(t *testing.T) {
	history := applyHistory(map[string]usageHistory{}, []Program{sampled(1, 5, 100)})
	programs := []Program{sampled(2, 9, 300)}
	applyHistory(history, programs)
	if !reflect.DeepEqual(programs[0].CPUHistory, []float64{9}) {
		t.Fatalf("history = %v", programs[0].CPUHistory)
	}
}

func TestApplyHistoryDropsStoppedPrograms(t *testing.T) {
	history := applyHistory(map[string]usageHistory{}, []Program{sampled(1, 5, 100)})
	programs := []Program{{Name: "web"}}
	history = applyHistory(history, programs)
	if len(history) != 0 || programs[0].CPUHistory == nil || len(programs[0].CPUHistory) != 0 ||
		programs[0].MemoryHistory == nil {
		t.Fatalf("history=%v program=%+v", history, programs[0])
	}
}

func TestDecodeProgramsFormatsRunTimes(t *testing.T) {
	programs, err := decodePrograms(map[string]any{
		"api": map[string]any{
			"state": "finished", "interval": "30s",
			"last_run_at": "2026-01-02 03:04:05", "next_run": "2026-01-02 03:04:35",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := func(value string) string {
		parsed, parseErr := time.ParseInLocation(time.DateTime, value, time.Local)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		return parsed.Format(time.RFC3339)
	}
	if got := programs[0]; got.LastRunAt != want("2026-01-02 03:04:05") ||
		got.NextRunAt != want("2026-01-02 03:04:35") {
		t.Fatalf("unexpected times: %+v", got)
	}
}
