# Crash recovery kills and relaunches orphans instead of re-adopting them

The daemon writes each running process's identity (PID, start time, kill grace) atomically to `meeseeks.sock.processes`. After a crash, the next daemon takes the instance lock, which proves the old daemon is dead. It then terminates every recorded orphan concurrently and relaunches the programs from config. Before signaling, it checks the start time and group leadership, so a reused PID is never hit, and it refuses PID <= 1 and its own PID. If any orphan cannot be stopped, the daemon keeps that orphan's record and refuses to start, so it never runs a second copy next to the survivor.

On Windows, a named object loses its name when its last handle closes, so the leader holds a duplicated, `SYNCHRONIZE`-only handle to its job (`Local\meeseeks-<pid>-<starttime>`). The job can then be reopened after a crash for as long as the leader lives.

**Considered Options**: re-adopting the orphans from saved state; `PR_SET_PDEATHSIG`, `cgroup.kill` or `KILL_ON_JOB_CLOSE`; logging failures and starting anyway (first version). On Windows: a Toolhelp parent-PID walk (misses descendants whose parent died, and PIDs get reused) and a helper process (one more thing that can die).

**Consequences**: if the leader is already dead at restart, its descendants keep running. On Linux, the start time is counted from boot (issue #83).
