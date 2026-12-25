//go:build darwin

package login

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/GustavoCaso/meeseeks/internal/logger"
)

// darwinService implements LoginService for macOS using LaunchAgent.
type darwinService struct {
	logger *logger.Logger
}

// getPlatformService returns the macOS-specific login service implementation.
func getPlatformService(logger *logger.Logger) Service {
	return &darwinService{
		logger: logger,
	}
}

// launchdServiceNotFound is what launchctl prints for a service launchd has not loaded.
const launchdServiceNotFound = "Could not find service"

const launchAgentTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.meeseeks</string>
    <key>ProgramArguments</key>
    <array>
        <string>{{.ExecutablePath}}</string>
        <string>start</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <dict>
        <key>SuccessfulExit</key>
        <false/>
    </dict>
    <key>StandardErrorPath</key>
    <string>{{.ConfigDir}}/meeseeks.error.log</string>
    <key>StandardOutPath</key>
    <string>{{.ConfigDir}}/meeseeks.out.log</string>
    <key>EnvironmentVariables</key>
    <dict>
        <key>MEESEEKS_CONFIG_DIR</key>
        <string>{{.ConfigDir}}</string>
    </dict>
</dict>
</plist>`

func (d *darwinService) Create(ctx context.Context, config ServiceConfig) (Defintion, error) {
	plistPath := LaunchAgentPath()

	// Check if service already exists
	if _, err := os.Stat(plistPath); err == nil {
		return "", fmt.Errorf("service already exists at %s", plistPath)
	}

	// Ensure LaunchAgents directory exists
	launchAgentDir := filepath.Dir(plistPath)
	if err := os.MkdirAll(launchAgentDir, 0750); err != nil {
		return "", fmt.Errorf("failed to create LaunchAgent directory: %w", err)
	}

	// Ensure config directory exists
	if err := os.MkdirAll(config.ConfigDir, 0750); err != nil {
		return "", fmt.Errorf("failed to create config directory: %w", err)
	}

	// Create plist file from template
	tmpl, err := template.New("plist").Parse(launchAgentTemplate)
	if err != nil {
		return "", fmt.Errorf("failed to parse plist template: %w", err)
	}

	file, err := os.Create(plistPath)
	if err != nil {
		return "", fmt.Errorf("failed to create plist file: %w", err)
	}
	defer file.Close()

	if execErr := tmpl.Execute(file, config); execErr != nil {
		return "", fmt.Errorf("failed to execute plist template: %w", execErr)
	}

	// Set appropriate permissions
	if chmodErr := os.Chmod(plistPath, 0600); chmodErr != nil {
		return "", fmt.Errorf("failed to set plist file permissions: %w", chmodErr)
	}

	validationCmd := exec.CommandContext(ctx, "plutil", "-lint", plistPath)
	output, validationCmdErr := validationCmd.CombinedOutput()
	if validationCmdErr != nil {
		return "", fmt.Errorf(
			"failed to validate service with plutil: %s, output: %s",
			validationCmdErr.Error(),
			string(output),
		)
	}
	okStatus := fmt.Sprintf("%s: OK\n", plistPath)

	if string(output) != okStatus {
		return "", fmt.Errorf(
			"invalid plist service defintion: %s, output: %s",
			plistPath,
			string(output),
		)
	}

	return Defintion(plistPath), nil
}

// Enable configures meeseeks to start automatically at user login on macOS.
func (d *darwinService) Enable(ctx context.Context, service Defintion) error {
	// Load the service using launchctl
	//nolint:gosec // the arguments are provided by the user
	cmd := exec.CommandContext(ctx, "launchctl", "load", string(service))
	if output, cmdErr := cmd.CombinedOutput(); cmdErr != nil {
		return fmt.Errorf(
			"failed to load service with launchctl: %s, output: %s",
			cmdErr.Error(),
			string(output),
		)
	}

	return nil
}

// Disable removes the automatic startup configuration for macOS.
func (d *darwinService) Disable(ctx context.Context) error {
	plistPath := LaunchAgentPath()

	// Check if service exists
	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		return fmt.Errorf("service %s not found", plistPath)
	}

	userID, err := exec.CommandContext(ctx, "id", "-u").CombinedOutput()
	if err != nil {
		return fmt.Errorf("fail to get user id: %w", err)
	}

	iD := strings.TrimSpace(string(userID))

	//nolint:gosec // the arguments are provided by the user
	cmd := exec.CommandContext(ctx, "launchctl", "bootout", fmt.Sprintf("gui/%s", iD), plistPath)
	output, err := cmd.CombinedOutput()

	if err != nil {
		d.logger.Warn(
			"Error unloading the service",
			"error",
			err.Error(),
			"message",
			string(output),
		)
	}

	// Remove the plist file
	if err = os.Remove(plistPath); err != nil {
		return fmt.Errorf("failed to remove plist file: %w", err)
	}

	return nil
}

// Status returns the current status of the login service on macOS.
func (d *darwinService) Status(ctx context.Context) (ServiceStatus, error) {
	status := ServiceStatus{}
	plistPath := LaunchAgentPath()

	// Check if plist file exists
	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		status.Enabled = false
		return status, nil
	}

	status.Enabled = true

	userID, err := exec.CommandContext(ctx, "id", "-u").CombinedOutput()
	if err != nil {
		return status, fmt.Errorf("fail to get user id: %w", err)
	}

	iD := strings.TrimSpace(string(userID))

	//nolint:gosec // the arguments are controlled by us
	cmd := exec.CommandContext(
		ctx, "launchctl", "print", fmt.Sprintf("gui/%s/%s", iD, LaunchAgentLabel))
	output, err := cmd.CombinedOutput()

	// launchctl fails for an agent that is installed but not loaded, which is not
	// running either.
	if err != nil && !strings.Contains(string(output), launchdServiceNotFound) {
		return status, fmt.Errorf("fail launchctl print: %w, output: %s", err, string(output))
	}
	status.Running = err == nil && launchdStateIsRunning(string(output))

	// Try to get last run time from log file
	logPath := getLogPath("out")
	if stat, statErr := os.Stat(logPath); statErr == nil {
		status.LastRun = stat.ModTime()
	}

	// The error log is only appended to, so for a running daemon it holds nothing
	// but the errors of earlier starts.
	if !status.Running {
		status.Error = lastErrors(getLogPath("error"))
	}

	return status, nil
}
