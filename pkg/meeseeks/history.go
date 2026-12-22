package meeseeks

import (
	"context"
	"sync"
	"time"

	"github.com/GustavoCaso/meeseeks/pkg/logger"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

const (
	// storageCallTimeout bounds one call to the storage.
	storageCallTimeout = 10 * time.Second
	// historyLoadTimeout is how long after a program is added its statistics wait
	// for the storage. Later reads show only the runs seen so far.
	historyLoadTimeout = time.Second
	// historyFlushTimeout bounds the wait for pending records on shutdown.
	historyFlushTimeout = 5 * time.Second
	// historyMaxPending is how many storage calls may wait. Past that, run
	// records are lost instead of using ever more memory.
	historyMaxPending = 1000
)

// history sits between the programs and the storage. It keeps each program's
// summary in memory and calls the storage from its own goroutine, so a slow or
// failing storage never delays a program or a status request.
type history struct {
	storage Storage
	logger  logger.Logger

	loadTimeout  time.Duration
	flushTimeout time.Duration
	maxPending   int

	mu      sync.Mutex
	entries map[string]*historyEntry // by program name, kept for removed programs
	pending []pendingCall
	// idle closes when the goroutine making the storage calls ends. It is nil
	// while nothing is pending.
	idle chan struct{}
	// closed means stop gave up on a storage that was too slow. Calls still
	// pending are dropped, and no new ones are accepted.
	closed bool
}

// pendingCall is a call waiting for the storage. lost runs instead of call if
// the call is dropped.
type pendingCall struct {
	call func(context.Context)
	lost func(reason string)
}

// historyEntry is the summary of one program's runs, stored or still pending.
type historyEntry struct {
	summary Summary
	// loaded closes once the stored summary was added, or could not be read.
	loaded       chan struct{}
	loadDeadline time.Time
	// needsLoad means the queue was full when the stored summary was due, so it is
	// requested again by the next record or summary.
	needsLoad bool
	// unsaved counts the runs recorded while needsLoad was set whose records never
	// reached the storage. The stored summary lacks them, so they are added to it.
	unsaved Totals
}

func newHistory(storage Storage, logger logger.Logger) *history {
	return &history{
		storage:      storage,
		logger:       logger,
		loadTimeout:  historyLoadTimeout,
		flushTimeout: historyFlushTimeout,
		maxPending:   historyMaxPending,
		entries:      make(map[string]*historyEntry),
	}
}

// track starts reading a program's stored summary, unless the name is already
// known. Runs recorded before the summary arrives are added to it.
func (h *history) track(programName string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if _, known := h.entries[programName]; known {
		return
	}

	entry := &historyEntry{loaded: make(chan struct{})}
	h.entries[programName] = entry

	if !h.loadLocked(programName, entry) {
		entry.needsLoad = true
		h.warn("could not read earlier runs of program", programName, "storage is too slow")
	}
}

// loadLocked queues reading a program's stored summary, and reports false if
// the queue is full. The stored runs are added to the runs recorded in this
// process since now, because everything recorded before is queued ahead of the
// read and is part of what it returns, except the unsaved runs. Callers must
// hold h.mu.
func (h *history) loadLocked(programName string, entry *historyEntry) bool {
	before := entry.summary
	queued := h.enqueueLocked(pendingCall{
		call: func(ctx context.Context) {
			defer close(entry.loaded)

			stored, err := h.storage.Summary(ctx, programName)
			if err != nil {
				h.warn("could not read earlier runs of program", programName, err.Error())
				return
			}

			h.mu.Lock()
			defer h.mu.Unlock()
			current := entry.summary
			// Every record queued before this read has been handled, so unsaved
			// is complete.
			unsaved := entry.unsaved
			entry.summary.Totals = Totals{
				Successful: stored.Totals.Successful + current.Totals.Successful - before.Totals.Successful +
					unsaved.Successful,
				Failed:  stored.Totals.Failed + current.Totals.Failed - before.Totals.Failed + unsaved.Failed,
				Retries: stored.Totals.Retries + current.Totals.Retries - before.Totals.Retries + unsaved.Retries,
			}
			if current.Last == before.Last && stored.Last != nil {
				entry.summary.Last = stored.Last
			}
		},
		lost: func(reason string) {
			defer close(entry.loaded)
			h.warn("could not read earlier runs of program", programName, reason)
		},
	})
	if queued {
		entry.needsLoad = false
		entry.loadDeadline = time.Now().Add(h.loadTimeout)
	}
	return queued
}

// record adds a completed run to its program's summary and hands it to the
// storage. The program must be tracked.
func (h *history) record(record RunRecord) {
	h.mu.Lock()
	defer h.mu.Unlock()

	entry := h.entries[record.ProgramName]
	if entry.needsLoad {
		// Queued before this record, so the stored summary does not include it.
		h.loadLocked(record.ProgramName, entry)
	}
	entry.summary.Totals = entry.summary.Totals.Add(record)
	entry.summary.Last = &record

	// Until the stored summary is queued, a lost record must be remembered, or
	// the read would drop its run from the totals.
	beforeLoad := entry.needsLoad
	unsavedLocked := func() {
		if beforeLoad {
			entry.unsaved = entry.unsaved.Add(record)
		}
	}
	unsaved := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		unsavedLocked()
	}

	queued := h.enqueueLocked(pendingCall{
		call: func(ctx context.Context) {
			if err := h.storage.Record(ctx, record); err != nil {
				unsaved()
				h.warn("run record lost", record.ProgramName, err.Error())
			}
		},
		lost: func(reason string) {
			unsaved()
			h.warn("run record lost", record.ProgramName, reason)
		},
	})
	if !queued {
		unsavedLocked()
		h.warn("run record lost", record.ProgramName, "storage is too slow")
	}
}

// summary returns a tracked program's summary. It waits for the stored part
// only until the program's load deadline.
func (h *history) summary(programName string) Summary {
	h.mu.Lock()
	entry := h.entries[programName]
	if entry.needsLoad {
		h.loadLocked(programName, entry)
	}
	wait := time.Until(entry.loadDeadline)
	if entry.needsLoad {
		wait = 0 // The queue is still full.
	}
	h.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-entry.loaded:
	case <-timer.C:
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	return entry.summary
}

// enqueueLocked schedules a storage call after the pending ones, and reports
// false if too many are pending. Callers must hold h.mu.
func (h *history) enqueueLocked(call pendingCall) bool {
	if h.closed || len(h.pending) >= h.maxPending {
		return false
	}

	h.pending = append(h.pending, call)
	if h.idle == nil {
		h.idle = make(chan struct{})
		go h.makePendingCalls()
	}
	return true
}

func (h *history) makePendingCalls() {
	for {
		h.mu.Lock()
		if len(h.pending) == 0 {
			close(h.idle)
			h.idle = nil
			h.mu.Unlock()
			return
		}
		call := h.pending[0]
		h.pending = h.pending[1:]
		h.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), storageCallTimeout)
		call.call(ctx)
		cancel()
	}
}

// flush waits until the storage has every record, up to flushTimeout. It
// reports whether it has.
func (h *history) flush(ctx context.Context) bool {
	h.mu.Lock()
	idle := h.idle
	h.mu.Unlock()

	if idle == nil {
		return true
	}

	timer := time.NewTimer(h.flushTimeout)
	defer timer.Stop()
	select {
	case <-idle:
		return true
	case <-ctx.Done():
	case <-timer.C:
		if h.logger != nil {
			h.logger.Warn("run records may be lost, storage is too slow")
		}
	}
	return false
}

// stop flushes for the last time. If the storage is too slow, the calls still
// waiting are dropped and logged as lost before stop returns, so neither the
// storage nor the logger is used after their owners close them. Only the call
// already in flight can still return later.
func (h *history) stop() {
	if h.flush(context.Background()) {
		return
	}

	h.mu.Lock()
	h.closed = true
	dropped := h.pending
	h.pending = nil
	h.mu.Unlock()

	for _, call := range dropped {
		call.lost("storage was too slow when meeseeks shut down")
	}
}

func (h *history) warn(msg, programName, reason string) {
	if h.logger != nil {
		h.logger.Warn(msg, "program", programName, "error", reason)
	}
}

// newRunRecord converts the result of a run. retry is 0 if it was not a retry.
func newRunRecord(programName string, retry int, result program.RunResult) RunRecord {
	record := RunRecord{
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
func lastExit(record *RunRecord) *program.ExitMetrics {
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
