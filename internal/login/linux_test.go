//go:build linux

package login

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxService_Create_ServiceAlreadyExists(t *testing.T) {
	setupLoginTestDir(t)
	testDir := setMeeseeksConfigDirForTest(t)

	service := &linuxService{}

	execPath := createTestExecutable(t, testDir)
	createTestConfig(t, testDir)

	ctx := t.Context()

	config := ServiceConfig{
		ExecutablePath: execPath,
		ConfigDir:      testDir,
	}

	if _, err := service.Create(ctx, config); err != nil {
		t.Fatalf("First Create() failed: %v", err)
	}

	_, err := service.Create(ctx, config)
	if err == nil {
		t.Error("Second Create() should have failed because service already exists")
	}

	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("Expected error about service already existing, got: %v", err)
	}
}

func TestLinuxService_Enable_RequiresSystemd(t *testing.T) {
	// Force systemctl lookup to fail by emptying PATH.
	t.Setenv("PATH", "")

	service := &linuxService{}

	err := service.Enable(t.Context(), Defintion("/tmp/meeseeks.service"))
	if err == nil {
		t.Fatal("Enable() should fail when systemd is unavailable")
	}
	if !strings.Contains(err.Error(), "systemd is required") {
		t.Errorf("expected systemd-required error, got: %v", err)
	}
}

// fakeSystemctl puts a systemctl first in PATH that runs script.
func fakeSystemctl(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "systemctl")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
		t.Fatalf("write systemctl: %v", err)
	}
	t.Setenv("PATH", dir)
}

func TestLinuxService_Status(t *testing.T) {
	setupLoginTestDir(t)
	configDir := setMeeseeksConfigDirForTest(t)
	unitPath, err := getUnitPath()
	if err != nil {
		t.Fatalf("getUnitPath() error = %v", err)
	}
	for path, content := range map[string]string{
		unitPath: "",
		filepath.Join(configDir, "meeseeks.out.log"):   "started\n",
		filepath.Join(configDir, "meeseeks.error.log"): strings.Repeat("old\n", 10) + "last\n",
	} {
		if err = os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	errorLog := filepath.Join(configDir, "meeseeks.error.log")

	tests := []struct {
		name, systemctl string
		running         bool
		wantError       string
	}{
		{name: "running", systemctl: "echo active", running: true},
		{name: "stopped", systemctl: "echo inactive; exit 3", wantError: lastErrors(errorLog)},
		{name: "crashed", systemctl: "echo failed; exit 3", wantError: lastErrors(errorLog)},
		{name: "restarting", systemctl: "echo activating; exit 3", wantError: lastErrors(errorLog)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeSystemctl(t, tt.systemctl)

			status, statusErr := (&linuxService{}).Status(t.Context())
			if statusErr != nil {
				t.Fatalf("Status() error = %v", statusErr)
			}
			if !status.Enabled || status.Running != tt.running || status.LastRun.IsZero() {
				t.Errorf("Status() = %+v, want it enabled, running = %t and a last run",
					status, tt.running)
			}
			if status.Error != tt.wantError {
				t.Errorf("Status().Error = %q, want %q", status.Error, tt.wantError)
			}
		})
	}

	t.Run("systemd cannot be asked", func(t *testing.T) {
		fakeSystemctl(t, "echo 'Failed to connect to bus' >&2; exit 1")

		_, statusErr := (&linuxService{}).Status(t.Context())
		if statusErr == nil || !strings.Contains(statusErr.Error(), "Failed to connect to bus") {
			t.Fatalf("Status() error = %v, want what systemctl printed", statusErr)
		}
	})
}

func TestLinuxService_Create_RendersUnit(t *testing.T) {
	root := t.TempDir()

	assertUnit(t, root, ServiceConfig{
		ExecutablePath: "/usr/local/bin/meeseeks",
		ConfigDir:      filepath.Join(root, "meeseeks"),
	}, `[Unit]
Description=meeseeks process manager

[Service]
Type=simple
ExecStart="/usr/local/bin/meeseeks" start
Restart=on-failure
Environment="MEESEEKS_CONFIG_DIR=<root>/meeseeks"
StandardOutput=append:<root>/meeseeks/meeseeks.out.log
StandardError=append:<root>/meeseeks/meeseeks.error.log

[Install]
WantedBy=default.target
`)
}

func TestLinuxService_Create_EscapesPaths(t *testing.T) {
	root := t.TempDir()

	assertUnit(t, root, ServiceConfig{
		ExecutablePath: "/opt/my apps/100% %h/meeseeks",
		ConfigDir:      filepath.Join(root, `my "cfg" 100% %h a\b`),
	}, `[Unit]
Description=meeseeks process manager

[Service]
Type=simple
ExecStart="/opt/my apps/100%% %%h/meeseeks" start
Restart=on-failure
Environment="MEESEEKS_CONFIG_DIR=<root>/my \"cfg\" 100%% %%h a\\b"
StandardOutput=append:<root>/my "cfg" 100%% %%h a\b/meeseeks.out.log
StandardError=append:<root>/my "cfg" 100%% %%h a\b/meeseeks.error.log

[Install]
WantedBy=default.target
`)
}

// assertUnit creates the service and compares the whole unit file with want, in
// which <root> stands for the test's temporary directory.
func assertUnit(t *testing.T, root string, config ServiceConfig, want string) {
	t.Helper()
	setupLoginTestDir(t)

	service := &linuxService{}
	def, err := service.Create(t.Context(), config)
	if err != nil {
		t.Fatalf("Create() failed: %v", err)
	}

	got, err := os.ReadFile(string(def))
	if err != nil {
		t.Fatalf("failed to read unit file: %v", err)
	}

	want = strings.ReplaceAll(want, "<root>", root)
	if string(got) != want {
		t.Errorf("unexpected unit file\n--- got\n%s\n--- want\n%s", got, want)
	}
}

func TestLinuxService_Create_PassesSystemdVerify(t *testing.T) {
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skipf("systemd-analyze not found, cannot validate the generated unit: %v", err)
	}

	for name, dirName := range map[string]string{
		"plain":   "meeseeks",
		"space":   "my apps",
		"percent": "100% %h",
	} {
		t.Run(name, func(t *testing.T) {
			setupLoginTestDir(t)

			dir := filepath.Join(t.TempDir(), dirName)
			if mkdirErr := os.MkdirAll(dir, 0750); mkdirErr != nil {
				t.Fatalf("failed to create %s: %v", dir, mkdirErr)
			}

			service := &linuxService{}
			def, createErr := service.Create(t.Context(), ServiceConfig{
				ExecutablePath: createTestExecutable(t, dir),
				ConfigDir:      dir,
			})
			if createErr != nil {
				t.Fatalf("Create() failed: %v", createErr)
			}

			// verify also loads the units ours depends on. Search only this
			// directory, so problems in the host's own units cannot fail the test.
			unitDir := t.TempDir()
			target := []byte("[Unit]\nDescription=Stub\n")
			targetPath := filepath.Join(unitDir, "basic.target")
			if writeErr := os.WriteFile(targetPath, target, 0600); writeErr != nil {
				t.Fatalf("failed to write %s: %v", targetPath, writeErr)
			}

			cmd := exec.CommandContext(t.Context(), analyze, "--user", "verify", string(def))
			cmd.Env = append(os.Environ(),
				"SYSTEMD_UNIT_PATH="+unitDir,
				"XDG_RUNTIME_DIR="+t.TempDir(),
			)

			// Some problems, such as an invalid log path, are warnings that leave
			// the exit code at 0, so any output is a failure.
			output, verifyErr := cmd.CombinedOutput()
			if verifyErr != nil || len(output) > 0 {
				t.Errorf("systemd-analyze verify: error %v, output:\n%s", verifyErr, output)
			}
		})
	}
}
