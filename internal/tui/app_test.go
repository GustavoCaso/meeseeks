package tui

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

func TestParseStatistics(t *testing.T) {
	t.Parallel()

	expected := map[string]meeseeks.Statistics{
		"web": {
			ProgramName: "web",
			State:       "running",
			Successful:  1,
			Interval:    "1m0s",
			Metrics: program.Metrics{
				Process: &program.ProcessMetrics{
					PID:       42,
					StartedAt: time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC),
					Uptime:    400 * 24 * time.Hour,
					Usage: &program.ResourceUsage{
						CPUPercent:  12.5,
						MemoryBytes: 1 << 40,
						Processes:   []program.ProcessUsage{{PID: 42, Name: "web"}},
					},
				},
				LastExit: &program.ExitMetrics{ExitCode: -1, Duration: time.Second},
			},
		},
	}

	encoded, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	var data any
	if err = json.Unmarshal(encoded, &data); err != nil {
		t.Fatal(err)
	}

	got, err := parseStatistics(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("expected %+v, got %+v", expected, got)
	}

	if _, err = parseStatistics("invalid"); err == nil {
		t.Fatal("expected an error for an unexpected format")
	}
}
