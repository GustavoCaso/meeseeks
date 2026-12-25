// Package memory keeps run records in memory.
package memory

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/storage"
)

// Storage keeps run records in memory, so they last until the process
// exits. Create one with New.
type Storage struct {
	limits storage.Limits

	mu      sync.Mutex
	records map[string][]storage.RunRecord // by program, in the order they were stored
	totals  map[string]storage.Totals
}

// New returns an empty in-memory storage.
func New(limits storage.Limits) *Storage {
	return &Storage{
		limits:  limits,
		records: make(map[string][]storage.RunRecord),
		totals:  make(map[string]storage.Totals),
	}
}

// Store implements storage.Storage.
func (s *Storage) Store(_ context.Context, record storage.RunRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := record.ProgramName
	s.totals[name] = s.totals[name].Add(record)

	s.records[name] = append(s.records[name], record)
	excess := len(s.records[name]) - s.limits.MaxRecordsPerProgram
	if s.limits.MaxRecordsPerProgram > 0 && excess > 0 {
		s.records[name] = slices.Delete(s.records[name], 0, excess)
	}

	s.deleteExpiredLocked(time.Now())
	return nil
}

// deleteExpiredLocked applies the age limit to every program, because one that
// no longer runs would otherwise keep its records forever. Each program's newest
// record stays, because it holds the program's last exit.
func (s *Storage) deleteExpiredLocked(now time.Time) {
	if s.limits.MaxAge <= 0 {
		return
	}

	oldest := now.Add(-s.limits.MaxAge)
	for name, records := range s.records {
		newest := len(records) - 1
		last := records[newest]
		older := slices.DeleteFunc(records[:newest], func(record storage.RunRecord) bool {
			return record.EndedAt().Before(oldest)
		})
		s.records[name] = append(older, last)
	}
}

// RecordsSince implements storage.Storage.
func (s *Storage) RecordsSince(
	_ context.Context,
	programName string,
	since time.Time,
) ([]storage.RunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	records := []storage.RunRecord{}
	for _, record := range s.records[programName] {
		if !record.StartedAt.Before(since) {
			records = append(records, record)
		}
	}
	slices.SortStableFunc(records, func(a, b storage.RunRecord) int {
		return a.StartedAt.Compare(b.StartedAt)
	})
	return records, nil
}

// Summary implements storage.Storage.
func (s *Storage) Summary(_ context.Context, programName string) (storage.Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	summary := storage.Summary{Totals: s.totals[programName]}
	if records := s.records[programName]; len(records) > 0 {
		last := records[len(records)-1]
		summary.Last = &last
	}
	return summary, nil
}
