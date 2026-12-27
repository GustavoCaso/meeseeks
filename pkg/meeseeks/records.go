package meeseeks

import (
	"context"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/storage"

	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// storageTimeout bounds one call to the storage. A storage that hangs delays only
// the program whose run is being recorded, by at most this long.
const storageTimeout = 10 * time.Second

// noopStorage is the default storage. It keeps nothing: statistics need only the
// summaries that meeseek holds itself.
type noopStorage struct{}

func (noopStorage) Store(context.Context, storage.RunRecord) error {
	return nil
}

func (noopStorage) RecordsSince(
	context.Context, string, time.Time,
) ([]storage.RunRecord, error) {
	return []storage.RunRecord{}, nil
}

func (noopStorage) Summary(context.Context, string) (storage.Summary, error) {
	return storage.Summary{}, nil
}

// unknownPrograms returns the names of the programs whose summary meeseek does
// not hold yet.
func (m *meeseek) unknownPrograms(programs map[string]program.Program) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var names []string
	for name := range programs {
		if _, known := m.summaries[name]; !known {
			names = append(names, name)
		}
	}
	return names
}

// storedSummary reads a program's stored summary. One that cannot be read
// starts empty. Callers must not hold m.mu, which would hold up every program.
func (m *meeseek) storedSummary(ctx context.Context, programName string) *storage.Summary {
	summary, err := m.storage.Summary(ctx, programName)
	if err != nil {
		m.warn("could not read earlier runs of program", programName, err)
		return &storage.Summary{}
	}
	return &summary
}

// storedSummaries reads the stored summary of each program, all within one
// storageTimeout. Like storedSummary, it must be called without m.mu.
func (m *meeseek) storedSummaries(programNames []string) map[string]*storage.Summary {
	ctx, cancel := context.WithTimeout(context.Background(), m.storageTimeout)
	defer cancel()

	summaries := make(map[string]*storage.Summary, len(programNames))
	for _, name := range programNames {
		summaries[name] = m.storedSummary(ctx, name)
	}
	return summaries
}

// record counts a completed run in its program's summary and stores it. A run
// whose record cannot be stored still counts. retry is 0 if it was not a retry.
func (m *meeseek) record(programName string, retry int, result program.RunResult) {
	record := newRunRecord(programName, retry, result)

	m.mu.Lock()
	summary := m.summaries[programName]
	if summary == nil {
		summary = &storage.Summary{}
		m.summaries[programName] = summary
	}
	summary.Totals = summary.Totals.Add(record)
	summary.Last = &record
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), m.storageTimeout)
	defer cancel()
	if err := m.storage.Store(ctx, record); err != nil {
		m.warn("run record lost", programName, err)
	}
}

// summaryLocked returns a copy of a program's summary. Callers must hold m.mu.
func (m *meeseek) summaryLocked(programName string) storage.Summary {
	if summary := m.summaries[programName]; summary != nil {
		return *summary
	}
	return storage.Summary{}
}

func (m *meeseek) warn(msg, programName string, err error) {
	if m.logger != nil {
		m.logger.Warn(msg, "program", programName, "error", err.Error())
	}
}

// newRunRecord converts the result of a run. retry is 0 if it was not a retry.
func newRunRecord(programName string, retry int, result program.RunResult) storage.RunRecord {
	record := storage.RunRecord{
		ProgramName: programName,
		Retry:       retry,
		StartedAt:   result.StartedAt,
		Duration:    result.Duration,
		State:       result.State,
		Interrupted: result.Interrupted,
	}
	if exit := result.Exit; exit != nil {
		record.ExitCode = &exit.ExitCode
		record.CPUTime = exit.CPUTime
		record.PeakMemoryBytes = exit.PeakMemoryBytes
		record.PeakProcesses = exit.PeakProcesses
		record.PeakThreads = exit.PeakThreads
	}
	return record
}

// lastExit converts a program's last record to the metrics of its last
// completed process. It returns nil if that run had no process.
func lastExit(record *storage.RunRecord) *program.ExitMetrics {
	if record == nil || record.ExitCode == nil {
		return nil
	}
	return &program.ExitMetrics{
		ExitCode:        *record.ExitCode,
		StartedAt:       record.StartedAt,
		Duration:        record.Duration,
		CPUTime:         record.CPUTime,
		PeakMemoryBytes: record.PeakMemoryBytes,
		PeakProcesses:   record.PeakProcesses,
		PeakThreads:     record.PeakThreads,
	}
}
