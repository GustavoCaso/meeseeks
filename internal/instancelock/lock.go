// Package instancelock keeps one meeseeks daemon per socket path.
package instancelock

import (
	"errors"
	"fmt"
	"os"
)

// ErrAlreadyRunning means another daemon owns this socket path.
var ErrAlreadyRunning = errors.New("meeseeks is already running")

// errLockHeld is returned by lockFile when another open file holds the lock.
var errLockHeld = errors.New("lock held")

// Lock guarantees one daemon per socket path. The kernel owns the lock
// and drops it when the process dies, so a crash cannot leave a stale lock the
// way a PID file can. The file is not inherited by programs, so an orphaned
// program cannot keep the lock after its daemon is gone.
//
// The file is never deleted. Removing it would let one daemon lock the old
// inode while another creates and locks a new file at the same path.
type Lock struct {
	file *os.File
}

// Path returns the lock file of the daemon listening on sockPath.
func Path(sockPath string) string {
	return sockPath + ".lock"
}

// Acquire takes the lock at path without waiting. It returns ErrAlreadyRunning
// if another daemon holds it.
func Acquire(path string) (*Lock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("failed to open instance lock: %w", err)
	}

	if err = lockFile(file); err != nil {
		_ = file.Close()
		if errors.Is(err, errLockHeld) {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("failed to acquire instance lock: %w", err)
	}

	return &Lock{file: file}, nil
}

// Release drops the lock, which closing the file does on every platform.
func (l *Lock) Release() error {
	return l.file.Close()
}
