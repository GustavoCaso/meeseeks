package program

import (
	"os"
	"testing"
	"time"
)

func TestParseProcStat(t *testing.T) {
	t.Parallel()

	stat := "7 (a) b (c) S 1 7 7 0 -1 0 0 0 0 0 150 50 0 0 20 0 4 0 99 1000 25 0"
	got, err := parseProcStat(7, []byte(stat))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := processSample{
		pid:       7,
		ppid:      1,
		name:      "a) b (c",
		startTime: 99,
		cpuTime:   2 * time.Second,
		memory:    25 * uint64(os.Getpagesize()),
		threads:   4,
	}
	if got != expected {
		t.Fatalf("expected %+v, got %+v", expected, got)
	}

	if _, err = parseProcStat(7, []byte("7 (short) S 1 7")); err == nil {
		t.Fatal("expected an error for a malformed stat")
	}
}
