package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/login"
)

const (
	launchctlPath = "/bin/launchctl"
	// serviceNotFound is what launchctl prints, with exit status 113, for a service launchd has not loaded.
	serviceNotFound = "Could not find service"
	reloadTimeout   = "5s"
	// daemonStopTimeout matches meeseeks exit.
	daemonStopTimeout = time.Minute
	// daemonStartTimeout matches the CLI's wait for a detached daemon.
	daemonStartTimeout = time.Minute
	daemonPollInterval = 100 * time.Millisecond
)

var errNoLaunchctl = errors.New("launchctl is not configured")

// runLaunchctl runs /bin/launchctl and returns its combined output.
func runLaunchctl(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, launchctlPath, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// daemonPID returns the daemon PID from its PID file, or 0 when the file is missing or invalid.
func daemonPID(pidFile string) int {
	data, err := os.ReadFile(pidFile)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

// processAlive reports whether a process with pid exists.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// waitExit blocks until the process with pid is gone or ctx is done.
func waitExit(ctx context.Context, pid int) error {
	ticker := time.NewTicker(daemonPollInterval)
	defer ticker.Stop()

	for processAlive(pid) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

func launchctlMessage(out string, err error) string {
	if out != "" {
		return out
	}
	return err.Error()
}

// Reload asks the daemon to re-read its configuration.
func (s *Service) Reload() error {
	ctx, cancel := s.actionContext()
	defer cancel()

	err := checkResponse(s.client.Reload(ctx, reloadTimeout))
	// Refresh before announcing the reload, so the frontend reconnects with the new
	// program list.
	s.refresh(ctx)
	if err != nil {
		return err
	}
	s.emit(eventReloaded, nil)
	return nil
}

// StopDaemon shuts the daemon down and waits until it is gone.
func (s *Service) StopDaemon() error {
	ctx, cancel := s.timeoutContext(s.stopTimeout)
	defer cancel()
	defer s.refresh(ctx)

	return s.stopDaemon(ctx)
}

// StartDaemon starts the daemon through its launch agent and waits until it answers.
func (s *Service) StartDaemon() error {
	ctx, cancel := s.timeoutContext(s.startTimeout)
	defer cancel()
	defer s.refresh(ctx)

	return s.startDaemon(ctx)
}

// RestartDaemon stops the daemon, then starts it again.
func (s *Service) RestartDaemon() error {
	// Only the launch agent can start the daemon again, so check for it before stopping:
	// a daemon started with meeseeks start -d would otherwise stay down.
	checkCtx, cancelCheck := s.requestContext()
	err := s.checkAgent(checkCtx)
	cancelCheck()
	if err != nil {
		return err
	}

	// Stop and start each get their own time budget, so a slow stop cannot shorten the
	// wait for the daemon to answer, and each timeout message names the right duration.
	stopCtx, cancelStop := s.timeoutContext(s.stopTimeout)
	defer cancelStop()
	defer s.refresh(stopCtx)

	if err = s.stopDaemon(stopCtx); err != nil {
		return err
	}

	startCtx, cancelStart := s.timeoutContext(s.startTimeout)
	defer cancelStart()
	return s.startDaemon(startCtx)
}

func (s *Service) stopDaemon(ctx context.Context) error {
	// Read the PID before shutdown, because the daemon deletes the file while stopping.
	pid := daemonPID(s.pidFile)
	if err := checkResponse(s.client.Shutdown(ctx)); err != nil {
		return err
	}

	err := s.client.WaitUntilStopped(ctx)
	if err == nil && pid > 0 {
		err = waitExit(ctx, pid)
	}
	if err != nil {
		return fmt.Errorf("the daemon did not stop within %s: %w", s.stopTimeout, err)
	}
	return nil
}

func (s *Service) startDaemon(ctx context.Context) error {
	if err := s.startAgent(ctx); err != nil {
		return err
	}
	return s.waitOnline(ctx)
}

// checkAgent reports an error unless startAgent can start the daemon: the launch
// agent is loaded, or its plist exists so it can be bootstrapped.
func (s *Service) checkAgent(ctx context.Context) error {
	domain := "gui/" + strconv.Itoa(os.Getuid())
	out, err := s.launchctl(ctx, "print", domain+"/"+login.LaunchAgentLabel)
	if err == nil {
		return nil
	}
	if !strings.Contains(out, serviceNotFound) {
		return errors.New("the meeseeks launch agent could not be checked (" +
			launchctlMessage(out, err) + "), so the daemon was not restarted")
	}
	if _, statErr := os.Stat(login.LaunchAgentPath()); statErr != nil {
		return errors.New("the daemon was not restarted: only the meeseeks launch agent " +
			"can start it again, and it is not installed; run meeseeks start-at-login enable " +
			"in a terminal, or restart the daemon there")
	}
	return nil
}

func (s *Service) startAgent(ctx context.Context) error {
	domain := "gui/" + strconv.Itoa(os.Getuid())
	out, err := s.launchctl(ctx, "kickstart", domain+"/"+login.LaunchAgentLabel)
	if err == nil {
		return nil
	}
	if !strings.Contains(out, serviceNotFound) {
		return errors.New("launchctl kickstart failed: " + launchctlMessage(out, err))
	}
	if out, err = s.launchctl(ctx, "bootstrap", domain, login.LaunchAgentPath()); err != nil {
		return errors.New("the meeseeks launch agent could not be loaded (" +
			launchctlMessage(out, err) + "); run meeseeks start-at-login enable in a terminal")
	}
	return nil
}

func (s *Service) waitOnline(ctx context.Context) error {
	ticker := time.NewTicker(daemonPollInterval)
	defer ticker.Stop()

	for {
		if checkResponse(s.client.StatisticsWithoutLogs(ctx, "")) == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the daemon did not answer within %s of starting; "+
				"check meeseeks.error.log next to config.yaml", s.startTimeout)
		case <-ticker.C:
		}
	}
}
