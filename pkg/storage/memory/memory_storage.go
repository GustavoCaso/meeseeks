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
	records map[string][]storage.RunRecord // by program, ordered by start time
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
func (s *Storage) deleteExpiredLocked(now time.Time) {
	if s.limits.MaxAge <= 0 {
		return
	}

	oldest := now.Add(-s.limits.MaxAge)
	for name, records := range s.records {
		s.records[name] = slices.DeleteFunc(records, func(record storage.RunRecord) bool {
			return record.EndedAt().Before(oldest)
		})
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
