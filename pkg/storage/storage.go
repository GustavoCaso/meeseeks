// Package storage defines the run records Meeseeks keeps and the Storage
// interface that keeps them.
package storage

import (
	"context"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// RunRecord is what is kept about one completed run. A retry is a run of its
// own, and so is a launch that failed to start a process. It holds neither the
// run's output nor its samples.
type RunRecord struct {
	// ProgramName is the name of the program the run belonged to.
	ProgramName string
	// Retry is which retry the run was, or 0 for a run that was not a retry.
	Retry int
	// StartedAt is when the run started, and Duration how long it took. The time
	// descendants needed to stop after the leader exited is not included.
	StartedAt time.Time
	Duration  time.Duration
	// State is the final state: finished, error or cancelled.
	State program.ProcessState
	// ExitCode is nil if no process started or its exit status is unknown. It is
	// -1 if a signal ended the process (Unix only). On Windows a stopped process
	// reports its exit status instead; check State (program.StateCancelled) to
	// tell portably whether a failed run was terminated.
	ExitCode *int
	// Interrupted means the run failed because a stop, reload or exit cut it
	// short, so it is neither a success nor a failure.
	Interrupted bool
	// CPUTime, PeakMemoryBytes, PeakProcesses and PeakThreads are what the run
	// used. The peaks are zero if the run ended before it was sampled.
	CPUTime         time.Duration
	PeakMemoryBytes uint64
	PeakProcesses   int
	PeakThreads     int
}

// EndedAt returns when the run ended.
func (r RunRecord) EndedAt() time.Time {
	return r.StartedAt.Add(r.Duration)
}

// Totals counts how all of a program's runs ended, including runs whose records
// have been deleted.
type Totals struct {
	Successful int
	Failed     int
	Retries    int
}

// Add returns the totals with one more run counted. Interrupted runs count as
// neither successful nor failed.
func (t Totals) Add(record RunRecord) Totals {
	switch {
	case record.Interrupted:
	case record.State == program.StateFinished:
		t.Successful++
	default:
		t.Failed++
	}
	if record.Retry > 0 {
		t.Retries++
	}
	return t
}

// Summary is what a storage knows about a program as a whole.
type Summary struct {
	Totals Totals
	// Last is the record stored last, or nil if there is none. Its start is not
	// always the latest: a replaced run can end after its successor, and the
	// system clock can be corrected.
	Last *RunRecord
}

// Storage keeps run records. Records belong to a program's name, whatever its
// configuration was when the run started.
//
// A Meeseek reads a program's Summary when the program is added, and calls
// Store from the goroutine of the run that ended, so calls for different
// programs can run at the same time. Each call gets a context with a deadline.
// Whoever opened a storage closes it, after Meeseek.Shutdown has returned: by
// then every call has returned.
//
// A storage may round times and durations down to the microsecond.
type Storage interface {
	// Store keeps a completed run and counts it in its program's totals, which
	// must not drop when old records are deleted. Totals.Add has the rules.
	Store(ctx context.Context, record RunRecord) error
	// RecordsSince returns the records of a program's runs that started at or after
	// since, ordered by start time. A zero since returns every record.
	RecordsSince(ctx context.Context, programName string, since time.Time) ([]RunRecord, error)
	// Summary returns a program's totals and last record. Both are empty for a
	// program that never ran.
	Summary(ctx context.Context, programName string) (Summary, error)
}

// Limits bounds how many run records a storage keeps. Whichever limit is
// reached first deletes records. Zero means no limit.
type Limits struct {
	// MaxAge is how long after its run ended a record is kept. The record a program
	// stored last is kept whatever its age, so Summary.Last outlives the limit.
	MaxAge time.Duration
	// MaxRecordsPerProgram is how many records each program keeps: the ones stored
	// last, whatever their start time.
	MaxRecordsPerProgram int
}
