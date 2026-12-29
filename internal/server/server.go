package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/api"
	"github.com/GustavoCaso/meeseeks/internal/instancelock"

	"github.com/GustavoCaso/meeseeks/internal/config"
	"github.com/GustavoCaso/meeseeks/internal/logger"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

type Server struct {
	meeseeks meeseeks.Meeseek
	// managerReady is set once meeseeks is, so requests and Wait can tell without the lock.
	managerReady atomic.Bool
	server       *http.Server
	lock         *instancelock.Lock
	sockPath     string
	configPath   string
	mu           sync.RWMutex
	running      bool
	logger       *logger.Logger
	timeout      time.Duration

	shutdownRequested chan struct{}
	shutdownOnce      sync.Once

	processes *processRegistry

	// cfg is the config last applied: read by New, then by each successful reload, so
	// a start after a stop sees the reloads in between.
	cfg          atomic.Pointer[config.Config]
	storage      config.StorageSettings // As of the last start.
	closeStorage func() error
}

func New(
	sockPath string,
	configPath string,
	logger *logger.Logger,
	timeout time.Duration,
) (*Server, error) {
	s := &Server{
		sockPath:   sockPath,
		configPath: configPath,
		logger:     logger,
		timeout:    timeout,

		shutdownRequested: make(chan struct{}),

		processes: newProcessRegistry(registryPath(sockPath), logger),
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}
	s.cfg.Store(cfg)

	return s, nil
}

func (s *Server) newHTTPServer() *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/statistics", s.needsManager(s.handleStatistics))
	mux.HandleFunc("/reload", s.needsManager(s.handleReload))
	mux.HandleFunc("/logs", s.needsManager(s.handleLogs))
	mux.HandleFunc("/follow-logs", s.needsManager(s.handleFollowLogs))
	mux.HandleFunc("/stop", s.needsManager(s.handleStop))
	mux.HandleFunc("/run-program", s.needsManager(s.handleRunProgram))
	mux.HandleFunc("/shutdown", s.handleShutdown)

	return &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
}

func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		return errors.New("server already running")
	}

	if err := os.MkdirAll(filepath.Dir(s.sockPath), 0750); err != nil {
		return fmt.Errorf("failed to create socket directory: %w", err)
	}

	// The lock must be held before touching the socket, which may belong to a
	// running daemon until the lock proves otherwise.
	lock, err := instancelock.Acquire(instancelock.Path(s.sockPath))
	if err != nil {
		return err
	}

	// Programs from a crashed daemon must be gone before new copies start.
	if err = s.processes.stopOrphans(); err != nil {
		_ = lock.Release()
		return err
	}

	if err = os.RemoveAll(s.sockPath); err != nil {
		_ = lock.Release()
		return fmt.Errorf("failed to remove existing socket: %w", err)
	}

	listenConfig := net.ListenConfig{}
	listener, err := listenConfig.Listen(ctx, "unix", s.sockPath)
	if err != nil {
		_ = lock.Release()
		return fmt.Errorf("failed to create socket: %w", err)
	}

	// The lock also keeps other daemons away from the run record database.
	if err = s.createManager(ctx); err != nil {
		_ = listener.Close()
		_ = lock.Release()
		return err
	}

	s.lock = lock
	s.running = true

	s.meeseeks.Start(ctx)

	if s.server == nil {
		s.server = s.newHTTPServer()
	}
	server := s.server // Stop clears the field.
	go func() {
		serveErr := server.Serve(listener)
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			s.logger.Fatal("Failed to start server", "error", serveErr)
		}
	}()

	return nil
}

// createManager opens the storage and adds the programs of the config last
// applied.
func (s *Server) createManager(ctx context.Context) error {
	cfg := s.cfg.Load()
	programs, err := s.createPrograms(cfg)
	if err != nil {
		return err
	}
	settings, err := cfg.Storage.Settings()
	if err != nil {
		return err
	}
	s.storage = settings

	storage, closeStorage := s.openStorage(ctx)
	manager := meeseeks.New(meeseeks.Logger(s.logger), meeseeks.WithStorage(storage))

	for _, prog := range programs {
		if addErr := manager.AddProgram(prog); addErr != nil {
			return errors.Join(
				fmt.Errorf("failed to add program %s: %w", prog.Name(), addErr), closeStorage())
		}
	}

	s.meeseeks = manager
	s.closeStorage = closeStorage
	s.managerReady.Store(true)
	return nil
}

func (s *Server) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running {
		return nil
	}

	errs := []error{}

	s.running = false

	if s.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
		defer cancel()
		err := s.server.Shutdown(ctx)
		errs = append(errs, err)
		// An http.Server cannot serve again after Shutdown, so the next Start creates
		// a new one.
		s.server = nil
	}

	errs = append(errs, os.RemoveAll(s.sockPath))
	// Shutdown returns once every run has been recorded.
	errs = append(errs, s.meeseeks.Shutdown(s.timeout))
	errs = append(errs, s.closeStorage())

	// Released last, so a new daemon cannot start while programs are stopping.
	errs = append(errs, s.lock.Release())
	s.lock = nil

	return errors.Join(errs...)
}

// Wait blocks until the programs have finished. It returns at once before a
// successful Start, when there are none.
func (s *Server) Wait(ctx context.Context) error {
	if !s.managerReady.Load() {
		return nil
	}
	return s.meeseeks.Wait(ctx)
}

// needsManager answers requests that arrive before Start created the manager.
func (s *Server) needsManager(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Not the lock, which Stop holds while it waits for requests to end.
		if !s.managerReady.Load() {
			w.Header().Set("Content-Type", "application/json")
			handleResponse(w, api.Response{Success: false, Error: "meeseeks has not started"})
			return
		}
		handler(w, r)
	}
}

// ShutdownRequested closes when a client asks the daemon to exit. The daemon's
// owner calls Stop, because a handler cannot wait for the server to shut down.
func (s *Server) ShutdownRequested() <-chan struct{} {
	return s.shutdownRequested
}

// createPrograms creates the programs of a config that LoadConfig validated.
func (s *Server) createPrograms(cfg *config.Config) ([]program.Program, error) {
	programs := make([]program.Program, 0, len(cfg.Programs))
	for _, programConfig := range cfg.Programs {
		prog, err := createProgramFromConfig(
			programConfig,
			s.logger,
			program.Tracker(s.processes),
		)
		if err != nil {
			return nil, fmt.Errorf(
				"failed to create program from configuration %s: %w", programConfig.Name, err)
		}

		programs = append(programs, prog)
	}
	return programs, nil
}

func (s *Server) handleStatistics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	programName := r.URL.Query().Get("program")
	// logs=false leaves out stdout and stderr, which can be large, for clients that
	// poll statistics and read logs another way.
	withoutLogs := r.URL.Query().Get("logs") == "false"

	if programName == "" {
		stats := s.meeseeks.Statistics()
		for name, stat := range stats {
			stats[name] = withLogs(stat, !withoutLogs)
		}
		handleResponse(w, api.Response{Success: true, Data: stats})
		return
	}

	stats, err := s.meeseeks.Statistic(programName)
	if err != nil {
		handleResponse(w, api.Response{Success: false, Error: err.Error()})
		return
	}
	handleResponse(w, api.Response{Success: true, Data: withLogs(stats, !withoutLogs)})
}

// withLogs returns stat, without its stdout and stderr unless include is set.
func withLogs(stat meeseeks.Statistics, include bool) meeseeks.Statistics {
	if !include {
		stat.Stdout = ""
		stat.Stderr = ""
	}
	return stat
}

//nolint:gocognit //The complexity is acceptable
func (s *Server) handleFollowLogs(w http.ResponseWriter, r *http.Request) {
	programName := r.URL.Query().Get("program")

	if programName == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		resp := api.Response{Success: false, Error: "program name required"}
		handleResponse(w, resp)
		return
	}

	subscribeToPreviousLogsString := r.URL.Query().Get("subscribe_to_previous_logs")
	subscribeToPreviousLogs, err := strconv.ParseBool(subscribeToPreviousLogsString)

	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		resp := api.Response{Success: false, Error: err.Error()}
		handleResponse(w, resp)
		return
	}

	ctx := r.Context()
	channel, subscribeError := s.meeseeks.SubscribeLogs(ctx, programName, subscribeToPreviousLogs)

	if subscribeError != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		resp := api.Response{Success: false, Error: subscribeError.Error()}
		handleResponse(w, resp)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	// Since we do not know how often programs log
	// we want to keep the connection open as long as the user want.
	_ = rc.SetWriteDeadline(time.Time{})

	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-channel:
			if !ok {
				return
			}
			if len(msg.Message) > 0 {
				data, dataErr := json.Marshal(map[string]any{
					"message":  msg.Message,
					"is_error": msg.IsError,
				})
				if dataErr != nil {
					return
				}
				_, err = fmt.Fprintf(w, "data: %s\n\n", data)
				if err != nil {
					return
				}
				err = rc.Flush()
				if err != nil {
					return
				}
			}
		}
	}
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	programName := r.URL.Query().Get("program")
	if programName == "" {
		resp := api.Response{Success: false, Error: "program name required"}
		handleResponse(w, resp)
		return
	}

	stats, err := s.meeseeks.Statistic(programName)
	if err != nil {
		resp := api.Response{Success: false, Error: "program not found"}
		handleResponse(w, resp)
		return
	}

	resp := api.Response{Success: true, Data: map[string]any{
		"stdout": stats.Stdout,
		"stderr": stats.Stderr,
	}}

	handleResponse(w, resp)
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	programName := r.URL.Query().Get("program")
	timeoutString := r.URL.Query().Get("timeout")
	if programName == "" {
		resp := api.Response{Success: false, Error: "program name required"}
		handleResponse(w, resp)
		return
	}

	duration, err := time.ParseDuration(timeoutString)
	if err != nil {
		resp := api.Response{
			Success: false,
			Error:   fmt.Sprintf("error parsing timeout %s. %s", timeoutString, err.Error()),
		}
		handleResponse(w, resp)
		return
	}

	// Stopping can outlast the server's write timeout while kill_grace runs.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	err = s.meeseeks.Stop(programName, duration)
	if err != nil {
		resp := api.Response{Success: false, Error: err.Error()}
		handleResponse(w, resp)
		return
	}
	resp := api.Response{Success: true, Data: fmt.Sprintf("%s stopped", programName)}
	handleResponse(w, resp)
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	timeoutString := r.URL.Query().Get("timeout")

	duration, err := time.ParseDuration(timeoutString)
	if err != nil {
		resp := api.Response{
			Success: false,
			Error:   fmt.Sprintf("error parsing timeout %s. %s", timeoutString, err.Error()),
		}
		handleResponse(w, resp)
		return
	}

	cfg, err := config.LoadConfig(s.configPath)
	if err != nil {
		resp := api.Response{
			Success: false,
			Error:   fmt.Sprintf("failed to load config: %s", err.Error()),
		}
		handleResponse(w, resp)
		return
	}

	programs, err := s.createPrograms(cfg)
	if err != nil {
		handleResponse(w, api.Response{Success: false, Error: err.Error()})
		return
	}

	s.warnIfStorageChanged(cfg)

	// Reloading can outlast the server's write timeout while kill_grace runs.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	if err = s.meeseeks.Reload(context.Background(), programs, duration); err != nil {
		handleResponse(w, api.Response{Success: false, Error: err.Error()})
		return
	}
	s.cfg.Store(cfg)

	resp := api.Response{Success: true, Data: "meeseek configuration reloaded!"}
	handleResponse(w, resp)
}

func (s *Server) handleRunProgram(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	programName := r.URL.Query().Get("program")
	if programName == "" {
		resp := api.Response{Success: false, Error: "program name required"}
		handleResponse(w, resp)
		return
	}

	runAsync := r.URL.Query().Get("async")
	async, err := strconv.ParseBool(runAsync)

	if err != nil {
		resp := api.Response{Success: false, Error: err.Error()}
		handleResponse(w, resp)
		return
	}

	var runErr error
	if async {
		runErr = s.meeseeks.RunAsync(programName)
	} else {
		// A synchronous run can outlast the server's write timeout.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		runErr = s.meeseeks.Run(programName)
	}

	if runErr != nil {
		resp := api.Response{
			Success: false,
			Error:   fmt.Sprintf("error executing program '%s'. %s", programName, runErr.Error()),
		}
		handleResponse(w, resp)
		return
	}

	resp := api.Response{Success: true}
	handleResponse(w, resp)
}

func (s *Server) handleShutdown(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	handleResponse(w, api.Response{Success: true, Data: "meeseeks stopping"})
	s.shutdownOnce.Do(func() { close(s.shutdownRequested) })
}

func handleResponse(w http.ResponseWriter, resp api.Response) {
	err := json.NewEncoder(w).Encode(resp)
	if err != nil {
		resp = api.Response{Success: false, Error: err.Error()}
		nestedError := json.NewEncoder(w).Encode(resp)
		if nestedError != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintf(w, "500 - %s", nestedError.Error())
		}
	}
}
