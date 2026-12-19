//go:build linux

package login

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

func TestLinuxService_Create_RendersUnit(t *testing.T) {
	setupLoginTestDir(t)
	testDir := setMeeseeksConfigDirForTest(t)

	service := &linuxService{}

	execPath := createTestExecutable(t, testDir)
	createTestConfig(t, testDir)

	config := ServiceConfig{
		ExecutablePath: execPath,
		ConfigDir:      testDir,
	}

	def, err := service.Create(t.Context(), config)
	if err != nil {
		t.Fatalf("Create() failed: %v", err)
	}

	data, err := os.ReadFile(string(def))
	if err != nil {
		t.Fatalf("failed to read unit file: %v", err)
	}

	content := string(data)
	for _, want := range []string{
		"Restart=on-failure",
		"WantedBy=default.target",
		execPath,
		"MEESEEKS_CONFIG_DIR=" + testDir,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("unit file missing %q\n---\n%s", want, content)
		}
	}
}

func TestLinuxService_Create_EscapesPaths(t *testing.T) {
	setupLoginTestDir(t)
	root := t.TempDir()

	service := &linuxService{}

	def, err := service.Create(t.Context(), ServiceConfig{
		ExecutablePath: "/opt/my apps/100% %h/meeseeks",
		ConfigDir:      filepath.Join(root, `my "cfg" 100% %h a\b`),
	})
	if err != nil {
		t.Fatalf("Create() failed: %v", err)
	}

	data, err := os.ReadFile(string(def))
	if err != nil {
		t.Fatalf("failed to read unit file: %v", err)
	}

	lines := strings.Split(string(data), "\n")
	for _, want := range []string{
		`ExecStart="/opt/my apps/100%% %%h/meeseeks" start`,
		`Environment="MEESEEKS_CONFIG_DIR=` + root + `/my \"cfg\" 100%% %%h a\\b"`,
		`StandardOutput=append:` + root + `/my "cfg" 100%% %%h a\b/meeseeks.out.log`,
		`StandardError=append:` + root + `/my "cfg" 100%% %%h a\b/meeseeks.error.log`,
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("unit file missing line %q\n---\n%s", want, data)
		}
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
