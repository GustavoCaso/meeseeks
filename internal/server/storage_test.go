package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/logger"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
	"github.com/GustavoCaso/meeseeks/pkg/storage/sqlite"
)

const (
	sqliteBlock = "storage:\n  type: sqlite\n"
	quickJob    = "programs:\n  - name: job\n    command: echo\n"
	longJob     = "programs:\n  - name: job\n    command: sleep\n    args: [\"30\"]\n"
)

func openSQLite(
	ctx context.Context,
	path string,
	limits meeseeks.Limits,
) (DatabaseStorage, error) {
	return sqlite.Open(ctx, path, limits)
}

// captureLog returns a logger and a function that reads what it logged. The
// test must not be parallel, because the logger picks up the standard streams.
func captureLog(t *testing.T) (*logger.Logger, func() string) {
	t.Helper()

	file, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatalf("create log: %v", err)
	}
	t.Cleanup(func() { _ = file.Close() })

	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = file, file //nolint:reassign // Restored below
	log := logger.New()
	os.Stdout, os.Stderr = stdout, stderr //nolint:reassign // Restores them

	return log, func() string {
		data, readErr := os.ReadFile(file.Name())
		if readErr != nil {
			t.Fatalf("read log: %v", readErr)
		}
		return string(data)
	}
}

func writeConfig(t *testing.T, dir, content string) string {
	t.Helper()

	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// startStorageServer starts a server in dir with the given config.
func startStorageServer(
	t *testing.T,
	dir, content string,
	log *logger.Logger,
	open DatabaseOpener,
) *Server {
	t.Helper()

	s, err := New(
		filepath.Join(dir, "meeseeks.sock"), writeConfig(t, dir, content), log, 2*time.Second,
		Database(open),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err = s.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Stop() })
	return s
}

// waitForJob polls the job's statistics through the client until done accepts them.
func waitForJob(t *testing.T, s *Server, done func(meeseeks.Statistics) bool) {
	t.Helper()

	var stats meeseeks.Statistics
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := NewClient(s.sockPath).Statistics(t.Context(), "job")
		if err != nil || !resp.Success {
			t.Fatalf("Statistics() = %+v, %v", resp, err)
		}
		data, err := json.Marshal(resp.Data)
		if err != nil {
			t.Fatalf("encode statistics: %v", err)
		}
		stats = meeseeks.Statistics{}
		if err = json.Unmarshal(data, &stats); err != nil {
			t.Fatalf("decode statistics: %v", err)
		}
		if done(stats) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("statistics never reached the expected state: %+v", stats)
}

func TestServer_SQLiteKeepsStatisticsAcrossRestarts(t *testing.T) {
	dir := shortTempDir(t)

	first := startStorageServer(t, dir, quickJob+sqliteBlock, logger.New(), openSQLite)
	waitForJob(t, first, func(s meeseeks.Statistics) bool { return s.Successful == 1 })
	if err := first.Stop(); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "meeseeks.db")); err != nil {
		t.Fatalf("no database next to the socket: %v", err)
	}

	delayed := quickJob + "    initial_delay: 1h\n" + sqliteBlock
	second := startStorageServer(t, dir, delayed, logger.New(), openSQLite)
	waitForJob(t, second, func(s meeseeks.Statistics) bool {
		return s.Successful == 1 && s.Metrics.LastExit != nil && s.State == "not started"
	})
}

func TestServer_RunsProgramsWithoutItsDatabase(t *testing.T) {
	dir := shortTempDir(t)
	path := filepath.Join(dir, "meeseeks.db")
	garbage := strings.Repeat("not a database ", 1000)
	if err := os.WriteFile(path, []byte(garbage), 0600); err != nil {
		t.Fatalf("write database: %v", err)
	}

	log, logged := captureLog(t)
	s := startStorageServer(t, dir, quickJob+sqliteBlock, log, openSQLite)
	waitForJob(t, s, func(s meeseeks.Statistics) bool { return s.Successful == 1 })

	output := logged()
	for _, want := range []string{
		"level=ERROR", "could not open the run record database", "meeseeks.db",
		"meeseeks exit", "move the file aside",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("log does not contain %q:\n%s", want, output)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != garbage {
		t.Fatalf("the unreadable database was changed (error: %v)", err)
	}
}

// fakeDatabase notes the order in which the server uses it.
type fakeDatabase struct {
	*meeseeks.MemoryStorage

	lockPath string
	mu       sync.Mutex
	events   []string
}

func (d *fakeDatabase) note(event string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, event)
}

// noteWithLock adds whether another daemon could take the instance lock.
func (d *fakeDatabase) noteWithLock(event string) {
	lock, err := acquireInstanceLock(d.lockPath)
	if err == nil {
		_ = lock.release()
		event += " without the lock"
	}
	d.note(event)
}

func (d *fakeDatabase) Record(ctx context.Context, record meeseeks.RunRecord) error {
	if record.Interrupted {
		d.note("record")
	}
	return d.MemoryStorage.Record(ctx, record)
}

func (d *fakeDatabase) Close() error {
	d.noteWithLock("close")
	return nil
}

func TestServer_UsesTheDatabaseOnlyWhileItHoldsTheLock(t *testing.T) {
	dir := shortTempDir(t)
	database := &fakeDatabase{
		MemoryStorage: meeseeks.NewMemoryStorage(meeseeks.Limits{}),
		lockPath:      instanceLockPath(filepath.Join(dir, "meeseeks.sock")),
	}
	open := func(context.Context, string, meeseeks.Limits) (DatabaseStorage, error) {
		database.noteWithLock("open")
		return database, nil
	}

	first := startStorageServer(t, dir, longJob+sqliteBlock, logger.New(), open)
	waitForJob(t, first, func(s meeseeks.Statistics) bool { return s.Metrics.Process != nil })

	second, err := New(first.sockPath, first.configPath, logger.New(), time.Second, Database(open))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err = second.Start(t.Context()); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second Start() error = %v, want %v", err, ErrAlreadyRunning)
	}

	if err = first.Stop(); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if got := strings.Join(database.events, ", "); got != "open, record, close" {
		t.Fatalf("database events = %q, want %q", got, "open, record, close")
	}
}

func TestServer_ReloadWarnsThatStorageNeedsARestart(t *testing.T) {
	const warning = "the storage configuration changed, restart meeseeks to apply it"

	dir := shortTempDir(t)
	log, logged := captureLog(t)
	s := startStorageServer(t, dir, quickJob, log, openSQLite)

	reload := func(content string) {
		t.Helper()
		writeConfig(t, dir, content)
		resp, err := NewClient(s.sockPath).Reload(t.Context(), "1s")
		if err != nil || !resp.Success {
			t.Fatalf("Reload() = %+v, %v", resp, err)
		}
	}

	// The default spelled out is not a change.
	reload(quickJob + "storage:\n  type: memory\n")
	if strings.Contains(logged(), warning) {
		t.Fatal("reload warned about an unchanged storage")
	}

	reload(quickJob + sqliteBlock)
	if !strings.Contains(logged(), warning) {
		t.Fatalf("reload did not warn about a changed storage:\n%s", logged())
	}
	if _, err := os.Stat(filepath.Join(dir, "meeseeks.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reload opened a database, stat error = %v", err)
	}
}
