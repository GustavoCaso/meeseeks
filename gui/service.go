package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/GustavoCaso/meeseeks/internal/server"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
)

const (
	pollInterval     = 2 * time.Second
	requestTimeout   = 10 * time.Second
	stopTimeout      = "5s"
	restartPause     = 100 * time.Millisecond
	logFlushInterval = 100 * time.Millisecond
	maxLogBatch      = 500

	eventState   = "state"
	eventLogs    = "logs"
	eventLogsEnd = "logs:end"
	eventShown   = "window:shown"
	// eventReloaded tells the frontend the daemon replaced changed programs. A log
	// stream stays attached to the instance it subscribed to, so it must reconnect.
	eventReloaded = "reloaded"

	stateRunning = "running"
	stateError   = "error"

	// neverRun is how the daemon formats the last run of a program that never ran.
	neverRun = "0001-01-01 00:00:00"
)

// ansiEscape matches CSI and OSC terminal sequences, which a log view cannot render.
var ansiEscape = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)

// daemonClient is the part of server.Client the GUI depends on.
type daemonClient interface {
	StatisticsWithoutLogs(ctx context.Context, programName string) (*server.Response, error)
	FollowLogs(ctx context.Context, programName string, previous bool, lines chan []byte) error
	Stop(ctx context.Context, programName, timeout string) (*server.Response, error)
	RunProgram(ctx context.Context, programName string, async bool) (*server.Response, error)
	Reload(ctx context.Context, timeout string) (*server.Response, error)
	Shutdown(ctx context.Context) (*server.Response, error)
	WaitUntilStopped(ctx context.Context) error
}

// Program is the view of a daemon program sent to the frontend.
type Program struct {
	Name       string `json:"name"`
	State      string `json:"state"`
	Successful int    `json:"successful"`
	Failed     int    `json:"failed"`
	Retries    int    `json:"retries"`
	Interval   string `json:"interval"`
	LastRunAt  string `json:"lastRunAt"`
	NextRunAt  string `json:"nextRunAt"`

	Process       *ProcessView `json:"process"`
	LastExit      *ExitView    `json:"lastExit"`
	CPUHistory    []float64    `json:"cpuHistory"`
	MemoryHistory []uint64     `json:"memoryHistory"`
}

// Snapshot is the daemon state at one point in time.
type Snapshot struct {
	Online   bool      `json:"online"`
	Error    string    `json:"error"`
	PID      int       `json:"pid"`
	Programs []Program `json:"programs"`
}

// LogLine is one line of program output.
type LogLine struct {
	Message string `json:"message"`
	IsError bool   `json:"isError"`
}

// LogBatch carries log lines for one frontend stream.
type LogBatch struct {
	Stream int       `json:"stream"`
	Lines  []LogLine `json:"lines"`
}

// LogEnd reports that a log stream closed.
type LogEnd struct {
	Stream int `json:"stream"`
}

// Service exposes daemon operations to the frontend.
type Service struct {
	client  daemonClient
	pidFile string
	// launchctl runs /bin/launchctl. main sets it to runLaunchctl; the default fails, so tests
	// never reach the real agent.
	launchctl func(ctx context.Context, args ...string) (string, error)
	// stopTimeout and startTimeout bound the daemon actions. Tests shorten them.
	stopTimeout  time.Duration
	startTimeout time.Duration
	emit         func(name string, data any)
	onState      func(Snapshot)

	// updateMu serializes fetching, committing and publishing state, so an older fetch
	// from a concurrent poll or refresh cannot overwrite or be emitted after a newer one.
	updateMu sync.Mutex
	mu       sync.RWMutex
	snapshot Snapshot
	baseCtx  context.Context //nolint:containedctx // Bound to the application lifetime.
	// history holds recent usage per program for the charts.
	history map[string]usageHistory

	logMu      sync.Mutex
	cancelLogs context.CancelFunc
	logsPaused bool
}

// NewService creates a Service that talks to the daemon through client. pidFile is the daemon's PID file.
func NewService(client daemonClient, pidFile string) *Service {
	return &Service{
		client:  client,
		pidFile: pidFile,
		launchctl: func(context.Context, ...string) (string, error) {
			return "", errNoLaunchctl
		},
		stopTimeout:  daemonStopTimeout,
		startTimeout: daemonStartTimeout,
		emit:         func(string, any) {},
		onState:      func(Snapshot) {},
		baseCtx:      context.Background(),
		history:      map[string]usageHistory{},
	}
}

// ServiceStartup starts polling the daemon. Wails calls it during application startup.
//
//nolint:unparam // Wails' ServiceStartup interface requires the error result.
func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	s.baseCtx = ctx
	s.mu.Unlock()

	s.refresh(ctx)
	go s.poll(ctx)
	return nil
}

// Snapshot returns the latest known daemon state.
func (s *Service) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot
}

// Start runs a program.
func (s *Service) Start(name string) error {
	ctx, cancel := s.requestContext()
	defer cancel()
	defer s.refresh(ctx)

	return checkResponse(s.client.RunProgram(ctx, name, true))
}

// Stop stops a program.
func (s *Service) Stop(name string) error {
	ctx, cancel := s.actionContext()
	defer cancel()
	defer s.refresh(ctx)

	return checkResponse(s.client.Stop(ctx, name, stopTimeout))
}

// Restart stops a program and runs it again.
func (s *Service) Restart(name string) error {
	ctx, cancel := s.actionContext()
	defer cancel()
	defer s.refresh(ctx)

	if err := checkResponse(s.client.Stop(ctx, name, stopTimeout)); err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(restartPause):
	}

	return checkResponse(s.client.RunProgram(ctx, name, true))
}

// FollowLogs replaces the active log stream. The frontend supplies stream so it
// can discard batches from a stream it has already left.
func (s *Service) FollowLogs(name string, stream int) error {
	s.logMu.Lock()
	if s.cancelLogs != nil {
		s.cancelLogs()
		s.cancelLogs = nil
	}
	if s.logsPaused {
		s.logMu.Unlock()
		return nil
	}

	s.mu.RLock()
	base := s.baseCtx
	s.mu.RUnlock()

	// Publish the cancel function before connecting and release the lock while
	// connecting: the daemon may not answer until the program logs, and switching
	// streams, StopLogs and pauseLogs must still be able to cancel this one.
	ctx, cancel := context.WithCancel(base)
	s.cancelLogs = cancel
	s.logMu.Unlock()

	lines := make(chan []byte, maxLogBatch)
	if err := s.client.FollowLogs(ctx, name, true, lines); err != nil {
		cancel()
		if ctx.Err() != nil {
			// A newer stream, StopLogs or pauseLogs cancelled this one.
			return nil //nolint:nilerr // A cancelled stream is not a failure.
		}
		return err
	}

	go s.pumpLogs(ctx, cancel, stream, lines)
	return nil
}

// StopLogs closes the active log stream.
func (s *Service) StopLogs() {
	s.logMu.Lock()
	defer s.logMu.Unlock()

	if s.cancelLogs != nil {
		s.cancelLogs()
		s.cancelLogs = nil
	}
}

// pauseLogs closes the stream while the window is hidden. WebKit suspends hidden
// pages, so events sent to one would queue without bound.
func (s *Service) pauseLogs() {
	s.logMu.Lock()
	defer s.logMu.Unlock()

	s.logsPaused = true
	if s.cancelLogs != nil {
		s.cancelLogs()
		s.cancelLogs = nil
	}
}

// resumeLogs allows streaming again. The frontend then requests a fresh stream.
func (s *Service) resumeLogs() {
	s.logMu.Lock()
	defer s.logMu.Unlock()

	s.logsPaused = false
}

func (s *Service) requestContext() (context.Context, context.CancelFunc) {
	return s.timeoutContext(requestTimeout)
}

// actionContext is for stop, restart and reload. They have no deadline, like the CLI's,
// because a program's kill_grace can legitimately keep them running for longer than
// requestTimeout. They end with the application.
func (s *Service) actionContext() (context.Context, context.CancelFunc) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return context.WithCancel(s.baseCtx)
}

func (s *Service) timeoutContext(d time.Duration) (context.Context, context.CancelFunc) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return context.WithTimeout(s.baseCtx, d)
}

func (s *Service) poll(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.update(ctx, true)
		}
	}
}

// refresh fetches fresh state after an action. It does not add a usage sample, so the
// charts keep one sample per poll interval.
func (s *Service) refresh(ctx context.Context) {
	s.update(ctx, false)
}

func (s *Service) update(ctx context.Context, sample bool) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()

	// A finished action may hold an expired context, but the UI still needs fresh state.
	reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestTimeout)
	defer cancel()

	next := s.fetch(reqCtx)

	s.mu.Lock()
	if sample {
		s.history = applyHistory(s.history, next.Programs)
	} else {
		attachHistory(s.history, next.Programs)
	}
	changed := !reflect.DeepEqual(s.snapshot, next)
	s.snapshot = next
	s.mu.Unlock()

	if changed {
		s.onState(next)
		s.emit(eventState, next)
	}
}

func (s *Service) fetch(ctx context.Context) Snapshot {
	// Polling never shows logs, so it leaves out the possibly unbounded output buffers.
	resp, err := s.client.StatisticsWithoutLogs(ctx, "")
	if err == nil {
		err = responseError(resp)
	}
	if err != nil {
		return Snapshot{Error: err.Error(), Programs: []Program{}}
	}

	programs, err := decodePrograms(resp.Data)
	if err != nil {
		return Snapshot{Error: err.Error(), Programs: []Program{}}
	}
	return Snapshot{Online: true, PID: daemonPID(s.pidFile), Programs: programs}
}

func (s *Service) pumpLogs(
	ctx context.Context,
	cancel context.CancelFunc,
	stream int,
	lines <-chan []byte,
) {
	defer cancel()

	ticker := time.NewTicker(logFlushInterval)
	defer ticker.Stop()

	batch := make([]LogLine, 0, maxLogBatch)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		s.emit(eventLogs, LogBatch{Stream: stream, Lines: batch})
		batch = make([]LogLine, 0, maxLogBatch)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			flush()
		case raw, ok := <-lines:
			if !ok {
				flush()
				s.emit(eventLogsEnd, LogEnd{Stream: stream})
				return
			}
			if line, valid := decodeLogLine(raw); valid {
				batch = append(batch, line)
			}
			if len(batch) >= maxLogBatch {
				flush()
			}
		}
	}
}

func checkResponse(resp *server.Response, err error) error {
	if err != nil {
		return err
	}
	return responseError(resp)
}

func responseError(resp *server.Response) error {
	if resp == nil {
		return errors.New("empty response from daemon")
	}
	if !resp.Success {
		return errors.New(resp.Error)
	}
	return nil
}

func decodePrograms(data any) ([]Program, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to encode statistics: %w", err)
	}

	stats := map[string]meeseeks.Statistics{}
	if err = json.Unmarshal(raw, &stats); err != nil {
		return nil, fmt.Errorf("failed to decode statistics: %w", err)
	}

	programs := make([]Program, 0, len(stats))
	for name, stat := range stats {
		item := Program{
			Name:          name,
			State:         stat.State,
			Successful:    stat.Successful,
			Failed:        stat.Failed,
			Retries:       stat.Retries,
			Interval:      stat.Interval,
			LastRunAt:     daemonTime(stat.LastRunAt),
			NextRunAt:     daemonTime(stat.NextRunAt),
			Process:       processView(stat.Metrics.Process),
			LastExit:      exitView(stat.Metrics.LastExit),
			CPUHistory:    []float64{},
			MemoryHistory: []uint64{},
		}
		if stat.LastRunAt == neverRun {
			item.NextRunAt = ""
		}
		programs = append(programs, item)
	}
	sort.Slice(programs, func(i, j int) bool { return programs[i].Name < programs[j].Name })
	return programs, nil
}

func decodeLogLine(raw []byte) (LogLine, bool) {
	if len(raw) == 0 {
		return LogLine{}, false
	}

	var parsed struct {
		Message string `json:"message"`
		IsError bool   `json:"is_error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return LogLine{Message: ansiEscape.ReplaceAllString(string(raw), "")}, true
	}
	return LogLine{
		Message: ansiEscape.ReplaceAllString(parsed.Message, ""),
		IsError: parsed.IsError,
	}, true
}

// trayLabel returns the menu bar text for a snapshot.
func trayLabel(snapshot Snapshot) string {
	if !snapshot.Online {
		return "Offline"
	}

	running, failed := 0, 0
	for _, program := range snapshot.Programs {
		switch program.State {
		case stateRunning:
			running++
		case stateError:
			failed++
		}
	}

	if failed > 0 {
		return fmt.Sprintf("%d running · %d failed", running, failed)
	}
	return fmt.Sprintf("%d running", running)
}
