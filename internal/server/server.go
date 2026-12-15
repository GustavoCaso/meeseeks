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
	"time"

	"github.com/GustavoCaso/meeseeks/internal/config"
	"github.com/GustavoCaso/meeseeks/internal/logger"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
	"github.com/GustavoCaso/meeseeks/pkg/program"
)

// ErrAlreadyRunning means another daemon owns this socket path.
var ErrAlreadyRunning = errors.New("meeseeks is already running")

type Server struct {
	meeseeks   meeseeks.Meeseek
	server     *http.Server
	lock       *instanceLock
	sockPath   string
	configPath string
	mu         sync.RWMutex
	running    bool
	logger     *logger.Logger
	timeout    time.Duration

	shutdownRequested chan struct{}
	shutdownOnce      sync.Once

	processes *processRegistry
}

type Response struct {
	Success bool   `json:"success"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

func New(
	sockPath string,
	configPath string,
	logger *logger.Logger,
	timeout time.Duration,
) (*Server, error) {
	s := &Server{
		meeseeks:   meeseeks.New(meeseeks.Logger(logger)),
		sockPath:   sockPath,
		configPath: configPath,
		logger:     logger,
		timeout:    timeout,

		shutdownRequested: make(chan struct{}),

		processes: newProcessRegistry(sockPath+".processes", logger),
	}

	err := s.loadConfig()
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/statistics", s.handleStatistics)
	mux.HandleFunc("/reload", s.handleReload)
	mux.HandleFunc("/logs", s.handleLogs)
	mux.HandleFunc("/follow-logs", s.handleFollowLogs)
	mux.HandleFunc("/stop", s.handleStop)
	mux.HandleFunc("/run-program", s.handleRunProgram)
	mux.HandleFunc("/shutdown", s.handleShutdown)

	s.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	return s, nil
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
	lock, err := acquireInstanceLock(instanceLockPath(s.sockPath))
	if err != nil {
		return err
	}

	// Programs from a crashed daemon must be gone before new copies start.
	if err = s.processes.stopOrphans(); err != nil {
		_ = lock.release()
		return err
	}

	if err = os.RemoveAll(s.sockPath); err != nil {
		_ = lock.release()
		return fmt.Errorf("failed to remove existing socket: %w", err)
	}

	listenConfig := net.ListenConfig{}
	listener, err := listenConfig.Listen(ctx, "unix", s.sockPath)
	if err != nil {
		_ = lock.release()
		return fmt.Errorf("failed to create socket: %w", err)
	}

	s.lock = lock
	s.running = true

	s.meeseeks.Start(ctx)

	go func() {
		if err = s.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Fatal("Failed to start server", "error", err)
		}
	}()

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
	}

	errs = append(errs, os.RemoveAll(s.sockPath))
	errs = append(errs, s.meeseeks.Shutdown(s.timeout))

	// Released last, so a new daemon cannot start while programs are stopping.
	errs = append(errs, s.lock.release())
	s.lock = nil

	return errors.Join(errs...)
}

func (s *Server) Wait(ctx context.Context) error {
	return s.meeseeks.Wait(ctx)
}

// ShutdownRequested closes when a client asks the daemon to exit. The daemon's
// owner calls Stop, because a handler cannot wait for the server to shut down.
func (s *Server) ShutdownRequested() <-chan struct{} {
	return s.shutdownRequested
}

func (s *Server) loadConfig() error {
	cfg, err := config.LoadConfig(s.configPath)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	for _, programConfig := range cfg.Programs {
		prog, programErr := createProgramFromConfig(
			programConfig,
			s.logger,
			program.Tracker(s.processes),
		)
		if programErr != nil {
			return programErr
		}

		if addErr := s.meeseeks.AddProgram(prog); addErr != nil {
			return fmt.Errorf("failed to add scheduled program %s: %w", programConfig.Name, addErr)
		}
	}

	return nil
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
		handleResponse(w, Response{Success: true, Data: stats})
		return
	}

	stats, err := s.meeseeks.Statistic(programName)
	if err != nil {
		handleResponse(w, Response{Success: false, Error: err.Error()})
		return
	}
	handleResponse(w, Response{Success: true, Data: withLogs(stats, !withoutLogs)})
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
		resp := Response{Success: false, Error: "program name required"}
		handleResponse(w, resp)
		return
	}

	subscribeToPreviousLogsString := r.URL.Query().Get("subscribe_to_previous_logs")
	subscribeToPreviousLogs, err := strconv.ParseBool(subscribeToPreviousLogsString)

	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		resp := Response{Success: false, Error: err.Error()}
		handleResponse(w, resp)
		return
	}

	ctx := r.Context()
	channel, subscribeError := s.meeseeks.SubscribeLogs(ctx, programName, subscribeToPreviousLogs)

	if subscribeError != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		resp := Response{Success: false, Error: subscribeError.Error()}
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
		resp := Response{Success: false, Error: "program name required"}
		handleResponse(w, resp)
		return
	}

	stats, err := s.meeseeks.Statistic(programName)
	if err != nil {
		resp := Response{Success: false, Error: "program not found"}
		handleResponse(w, resp)
		return
	}

	resp := Response{Success: true, Data: map[string]any{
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
		resp := Response{Success: false, Error: "program name required"}
		handleResponse(w, resp)
		return
	}

	duration, err := time.ParseDuration(timeoutString)
	if err != nil {
		resp := Response{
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
		resp := Response{Success: false, Error: err.Error()}
		handleResponse(w, resp)
		return
	}
	resp := Response{Success: true, Data: fmt.Sprintf("%s stopped", programName)}
	handleResponse(w, resp)
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	timeoutString := r.URL.Query().Get("timeout")

	duration, err := time.ParseDuration(timeoutString)
	if err != nil {
		resp := Response{
			Success: false,
			Error:   fmt.Sprintf("error parsing timeout %s. %s", timeoutString, err.Error()),
		}
		handleResponse(w, resp)
		return
	}

	cfg, err := config.LoadConfig(s.configPath)
	if err != nil {
		resp := Response{
			Success: false,
			Error:   fmt.Sprintf("failed to load config: %s", err.Error()),
		}
		handleResponse(w, resp)
		return
	}

	programs := []program.Program{}

	for _, programConfig := range cfg.Programs {
		prog, programErr := createProgramFromConfig(
			programConfig,
			s.logger,
			program.Tracker(s.processes),
		)
		if programErr != nil {
			resp := Response{
				Success: false,
				Error: fmt.Sprintf(
					"failed to create program from configuration %s: %s",
					programConfig.Name,
					programErr.Error(),
				),
			}
			handleResponse(w, resp)
			return
		}

		programs = append(programs, prog)
	}

	// Reloading can outlast the server's write timeout while kill_grace runs.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	s.meeseeks.Reload(context.Background(), programs, duration)
	resp := Response{Success: true, Data: "meeseek configuration reloaded!"}
	handleResponse(w, resp)
}

func (s *Server) handleRunProgram(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	programName := r.URL.Query().Get("program")
	if programName == "" {
		resp := Response{Success: false, Error: "program name required"}
		handleResponse(w, resp)
		return
	}

	runAsync := r.URL.Query().Get("async")
	async, err := strconv.ParseBool(runAsync)

	if err != nil {
		resp := Response{Success: false, Error: err.Error()}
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
		resp := Response{
			Success: false,
			Error:   fmt.Sprintf("error executing program '%s'. %s", programName, runErr.Error()),
		}
		handleResponse(w, resp)
		return
	}

	resp := Response{Success: true}
	handleResponse(w, resp)
}

func (s *Server) handleShutdown(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	handleResponse(w, Response{Success: true, Data: "meeseeks stopping"})
	s.shutdownOnce.Do(func() { close(s.shutdownRequested) })
}

func handleResponse(w http.ResponseWriter, resp Response) {
	err := json.NewEncoder(w).Encode(resp)
	if err != nil {
		resp = Response{Success: false, Error: err.Error()}
		nestedError := json.NewEncoder(w).Encode(resp)
		if nestedError != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintf(w, "500 - %s", nestedError.Error())
		}
	}
}
