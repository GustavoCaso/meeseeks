package meeseeks

import (
	"context"
	"slices"
	"sync"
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
	// -1 if a signal ended the process.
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
	// Last is the record with the latest start, or nil if there is none.
	Last *RunRecord
}

// Storage keeps run records. Records belong to a program's name, whatever its
// configuration was when the run started.
//
// A Meeseek calls it from one goroutine at a time and never while a caller
// waits to start or stop a program. Each call gets a context with a deadline.
// Whoever opened a storage closes it, after Meeseek.Shutdown has returned. If the
// storage was too slow, Shutdown drops the calls still waiting after 5 seconds,
// but the one call already in flight may still return afterwards.
type Storage interface {
	// Record stores a completed run and counts it in its program's totals, which
	// must not drop when old records are deleted. Totals.Add has the rules.
	Record(ctx context.Context, record RunRecord) error
	// Records returns the records of a program's runs that started at or after
	// since, ordered by start time. A zero since returns every record.
	Records(ctx context.Context, programName string, since time.Time) ([]RunRecord, error)
	// Summary returns a program's totals and last record. Both are empty for a
	// program that never ran.
	Summary(ctx context.Context, programName string) (Summary, error)
}

// Limits bounds how many run records a storage keeps. Whichever limit is
// reached first deletes the oldest records. Zero means no limit.
type Limits struct {
	// MaxAge is how long after its run ended a record is kept.
	MaxAge time.Duration
	// MaxRecordsPerProgram is how many records each program keeps.
	MaxRecordsPerProgram int
}

// MemoryStorage keeps run records in memory, so they last until the process
// exits. Create one with NewMemoryStorage.
type MemoryStorage struct {
	limits Limits

	mu      sync.Mutex
	records map[string][]RunRecord // by program, ordered by start time
	totals  map[string]Totals
}

// NewMemoryStorage returns an empty in-memory storage.
func NewMemoryStorage(limits Limits) *MemoryStorage {
	return &MemoryStorage{
		limits:  limits,
		records: make(map[string][]RunRecord),
		totals:  make(map[string]Totals),
	}
}

// Record implements Storage.
func (s *MemoryStorage) Record(_ context.Context, record RunRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := record.ProgramName
	s.totals[name] = s.totals[name].Add(record)

	records := s.records[name]
	position := len(records)
	for position > 0 && records[position-1].StartedAt.After(record.StartedAt) {
		position--
	}
	records = slices.Insert(records, position, record)

	if limit := s.limits.MaxRecordsPerProgram; limit > 0 && len(records) > limit {
		records = slices.Delete(records, 0, len(records)-limit)
	}
	s.records[name] = records

	s.deleteExpiredLocked(time.Now())
	return nil
}

// deleteExpiredLocked applies the age limit to every program, because one that
// no longer runs would otherwise keep its records forever.
func (s *MemoryStorage) deleteExpiredLocked(now time.Time) {
	if s.limits.MaxAge <= 0 {
		return
	}

	oldest := now.Add(-s.limits.MaxAge)
	for name, records := range s.records {
		s.records[name] = slices.DeleteFunc(records, func(record RunRecord) bool {
			return record.EndedAt().Before(oldest)
		})
	}
}

// Records implements Storage.
func (s *MemoryStorage) Records(
	_ context.Context,
	programName string,
	since time.Time,
) ([]RunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	records := []RunRecord{}
	for _, record := range s.records[programName] {
		if !record.StartedAt.Before(since) {
			records = append(records, record)
		}
	}
	return records, nil
}

// Summary implements Storage.
func (s *MemoryStorage) Summary(_ context.Context, programName string) (Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	summary := Summary{Totals: s.totals[programName]}
	if records := s.records[programName]; len(records) > 0 {
		last := records[len(records)-1]
		summary.Last = &last
	}
	return summary, nil
}
