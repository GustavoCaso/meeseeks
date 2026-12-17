# One daemon per config directory, enforced by a kernel-held lock

Before touching the socket, the daemon takes an exclusive, non-blocking lock on `meeseeks.sock.lock`: `flock` on Unix, `LockFileEx` on Windows. The kernel releases the lock when the process dies, so a crash cannot leave a stale lock, and the lock file is never deleted. The daemon releases the lock last, after every run has stopped, and `exit` waits for that release to know the daemon is gone. Holding the lock also proves to a new daemon that the old one is dead (ADR-0016).

**Considered Options**: a PID file as the liveness check (stale after crashes, and written only in detached mode); `fcntl` locks.
