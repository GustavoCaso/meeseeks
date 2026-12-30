//go:build windows

package login

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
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
	// A name of its own, so that the test never touches a real meeseeks task.
	name := "meeseeks-test-" + strconv.Itoa(os.Getpid())
	schtasks := func(args ...string) {
		t.Helper()
		output, err := exec.CommandContext(t.Context(), "schtasks", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("schtasks %v: %v, output: %s", args, err, output)
		}
	}
	isRunning := func() bool {
		t.Helper()
		running, err := taskIsRunning(t.Context(), name)
		if err != nil {
			t.Fatalf("taskIsRunning() error = %v", err)
		}
		return running
	}

	if _, err := taskIsRunning(t.Context(), name); err == nil {
		t.Fatal("taskIsRunning() of a missing task did not fail")
	}

	schtasks(
		"/create",
		"/tn",
		name,
		"/tr",
		"ping -n 60 127.0.0.1",
		"/sc",
		"ONCE",
		"/st",
		"00:00",
		"/f",
	)
	t.Cleanup(func() {
		_ = exec.Command("schtasks", "/end", "/tn", name).Run()
		_ = exec.Command("schtasks", "/delete", "/tn", name, "/f").Run()
	})
	if isRunning() {
		t.Fatal("a task that never ran is reported as running")
	}

	schtasks("/run", "/tn", name)
	deadline := time.Now().Add(30 * time.Second)
	for !isRunning() {
		if time.Now().After(deadline) {
			t.Fatal("a running task is not reported as running")
		}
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
