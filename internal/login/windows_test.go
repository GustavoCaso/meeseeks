//go:build windows

package login

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWindowsService_Create_ServiceAlreadyExists(t *testing.T) {
	setupLoginTestDir(t)
	testDir := setMeeseeksConfigDirForTest(t)

	service := &windowsService{}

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

func TestWindowsService_Create_RendersTaskXML(t *testing.T) {
	setupLoginTestDir(t)
	testDir := setMeeseeksConfigDirForTest(t)

	service := &windowsService{}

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

	raw, err := os.ReadFile(string(def))
	if err != nil {
		t.Fatalf("failed to read task file: %v", err)
	}

	// File must be UTF-16LE with BOM for schtasks /xml.
	if len(raw) < 2 || raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatalf("task xml missing UTF-16LE BOM, got prefix %x", raw[:min(2, len(raw))])
	}

	content := decodeUTF16LE(t, raw[2:])
	for _, want := range []string{
		"<LogonTrigger>",
		"<RestartOnFailure>",
		execPath,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("task xml missing %q\n---\n%s", want, content)
		}
	}
}

func TestTaskIsRunning(t *testing.T) {
	t.Parallel()

	const task = "\r\nFolder: \\\r\nHostName:      PC\r\nTaskName:      \\meeseeks\r\n" +
		"Next Run Time: N/A\r\nStatus:        "
	for state, want := range map[string]bool{"Running": true, "Ready": false} {
		if got := taskIsRunning(
			task + state + "\r\nRepeat: Stop If Still Running: Disabled\r\n",
		); got != want {
			t.Errorf("taskIsRunning() of a task with status %s = %t, want %t", state, got, want)
		}
	}
}

func TestTaskIsRunning_StoppedTask(t *testing.T) {
	// A name of its own, so that the test never touches a real meeseeks task.
	name := "meeseeks-test-" + strconv.Itoa(os.Getpid())
	schtasks := func(args ...string) string {
		t.Helper()
		//nolint:gosec // the arguments are controlled by the test
		output, err := exec.CommandContext(t.Context(), "schtasks", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("schtasks %v: %v, output: %s", args, err, output)
		}
		return string(output)
	}
	schtasks("/create", "/tn", name, "/tr", "cmd /c exit", "/sc", "ONCE", "/st", "00:00", "/f")
	t.Cleanup(func() {
		//nolint:gosec // the name is controlled by the test
		_ = exec.Command("schtasks", "/delete", "/tn", name, "/f").Run()
	})

	output := schtasks("/query", "/tn", name, "/fo", "LIST", "/v")
	if taskIsRunning(output) {
		t.Fatalf("a task that never ran is reported as running, output:\n%s", output)
	}
}

func decodeUTF16LE(t *testing.T, b []byte) string {
	t.Helper()
	if len(b)%2 != 0 {
		t.Fatalf("odd-length UTF-16 body: %d bytes", len(b))
	}
	u16 := make([]uint16, len(b)/2)
	for i := range u16 {
		u16[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u16))
}
