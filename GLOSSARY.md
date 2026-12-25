# Meeseeks

Meeseeks is a per-user process manager: it starts configured programs once or on a schedule, watches them while they run, and stops them cleanly. It is used as a CLI with a background daemon or as a Go package.

## Programs and runs

**Program**:
A configured command that meeseeks manages, with its schedule, retries, deadline, kill grace and callbacks.
_Avoid_: job, service, task

**Run**:
One execution of a program, from start until its leader has exited and its output is done.
_Avoid_: attempt, execution, process

**Supervision**:
One managed lifecycle of a program: its initial delay, runs, retries and schedule. A program can have several at once, such as a scheduled one and a manual `run`.
_Avoid_: launch, supervisor

**Retry**:
An extra run started after a failed run, up to the program's retry count.

**Callback**:
A command run after a run ends, chosen by whether the run succeeded or failed, and told how it ended.
_Avoid_: hook

## Processes

**Leader**:
The process meeseeks starts for a run; every other process of the run descends from it.
_Avoid_: main process, initial command, top process

**Descendant**:
A process started, directly or indirectly, by the leader.
_Avoid_: child (unless it means a direct child), background process (unless it outlived the leader)

**Process group**:
The set of a run's processes that meeseeks tracks, measures and stops together.
_Avoid_: process tree, job

**Process identity**:
What tells one process apart from a later process that reuses its PID: the PID together with the process's start time and, on Linux, the ID of the boot it started in.

**Orphan**:
A process left running by a daemon that crashed, which the next daemon finds and stops.
_Avoid_: leftover; do not use for a process whose parent exited (that is a **reparented process**)

**Reparented process**:
A process whose parent exited while it kept running, shown without its original parent.
_Avoid_: orphan

## Ending a run

**Natural exit**:
The leader exits on its own, without meeseeks asking it to stop.

**Termination**:
meeseeks ending a run: first a graceful stop request to the process group, then a forced kill once the kill grace runs out.
_Avoid_: kill, shutdown

**Deadline**:
The longest a run may take before meeseeks terminates it.
_Avoid_: timeout

**Kill grace**:
How long a terminated run gets to clean up between the graceful stop request and the forced kill.
_Avoid_: grace period, timeout

**Stop**:
A request to end a program's supervisions and terminate its current run.

**Exit**:
A request for the daemon itself to stop, ending every program first.
_Avoid_: shutdown (ambiguous between run, program and daemon)

**Finished**:
A run whose leader exited 0 before its deadline passed or its context was cancelled. A run that exits 0 after meeseeks asked it to stop, such as on `stop`, `reload` or `exit`, also counts.

**Error**:
A run that failed on its own or could not start. Two kinds of terminated run also count: one that exits 0 after its deadline passed or its context was cancelled, and, on Unix, one that handles the stop request and exits with a failure status instead of dying from the signal.
_Avoid_: failure (for the state; "failed" is fine for the statistic)

**Cancelled**:
A run that failed because meeseeks terminated it. On Unix its leader died from the signal. On Windows, which has no signals, any failed exit after meeseeks asked for the stop counts.
_Avoid_: killed, stopped

**Interrupted**:
A run that failed because a stop, reload or exit cut it short. It counts as neither a success nor a failure. This is separate from its final state, which is still error or cancelled, and a missed deadline is not an interruption.
_Avoid_: cancelled (that is a final state)

## The daemon

**Daemon**:
The background meeseeks process that owns every program for one config directory and answers CLI and TUI requests.
_Avoid_: server, supervisor

**Daemon command**:
A CLI command that talks to the running daemon rather than reading the config itself, such as `status`, `run`, `stop`, `logs`, `reload` and `exit`.

**Config directory**:
The one directory that holds a daemon's config, socket, lock and logs. It identifies which daemon a command talks to.
_Avoid_: config path, config file

**Reload**:
Re-reading the config and applying only the differences: new programs start, changed ones restart, removed ones stop, and the rest are left as they are: running ones keep running, and finished or stopped ones are not rerun.

**Desktop app**:
The macOS window and menu-bar status for meeseeks. Like the CLI and TUI, it is a client of the daemon.
_Avoid_: tray app

**Start-at-login**:
Registering the daemon with the operating system so it starts when the user logs in and restarts after a crash.
_Avoid_: auto-start, login service

## Observing programs

**Metrics**:
Resource usage of a running program's process group: CPU, memory, uptime and process count.
_Avoid_: statistics, stats

**Statistics**:
Counts of how a program's runs ended: successes, failures and retries. Every retry is a run of its own, and interrupted runs are left out of successes and failures.
_Avoid_: metrics

**Sample**:
One reading of a process group's resource usage, taken at a fixed interval while a run is alive.

**Run record**:
What is kept about one completed run: which program it belonged to, when it started, how long it took, how it ended, whether it was interrupted, which retry it was and what it used. It holds neither the run's output nor its samples.
_Avoid_: history entry, log, metrics (those describe a running program)

**Storage**:
Where run records are kept, chosen per daemon. Depending on the choice, records last until the daemon stops or survive it.
_Avoid_: state, database, backend

**Last exit**:
The summary of a program's most recent completed run: how it ended, when, and what it used.
_Avoid_: last run, last process
