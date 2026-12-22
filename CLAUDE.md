# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Meeseeks is a process manager for Go applications that can be used both as a CLI tool and as a reusable Go package. It manages multiple programs with support for one-time execution and interval-based scheduling.

## Development Commands

The project uses a Makefile for common development tasks:

- **Build**: `make build` - Builds the CLI binary as `meeseeks`
- **Test**: `make test` - Runs all tests with `go test ./...`
- **Race test**: `make test-race` - Runs all tests with `-race`. Run it for every bug fix: the race stress tests only assert under `-race`.
- **Lint**: `make lint` - Runs `golangci-lint run`
- **Format**: `make format` - Formats code with `golangci-lint fmt .`
- **Coverage**: `make generate-test-coverage` - Generates test coverage report and opens it
- **Clean**: `make clean` - Removes build artifacts

## Architecture

### Core Components

1. **CLI Layer** (`cmd/meeseeks/`) - Command-line interface with subcommands:
   - `start` - Start programs from config
   - `status` - Show program status
   - `run` - Execute specific program (supports `-f` flag for real-time log output)
   - `logs` - View program logs
   - `stop` - Stop programs
   - `reload` - Reload configuration
   - `exit` - Stop meeseeks daemon
   - `start-at-login` - Manage auto-start at login
   - `tui` - Interactive terminal UI (requires daemon running)

2. **Core Package** (`pkg/meeseeks/`) - Main process manager:
   - `Meeseek` interface - Main orchestrator for multiple programs
   - Supervisions - run each `program.Program`'s initial delay, retries and schedule (ADR-0011)
   - Each completed run is kept as one run record in a `storage.Storage` (`pkg/storage`, ADR-0030). Without `WithStorage`, a no-op storage keeps nothing and statistics come from the summaries meeseek holds. Every implementation that keeps records is tested with `storage.AssertStorageLogic`. `records.go` reads a program's stored summary when it is added, and stores each run from the goroutine that ran it, with a timeout
   - Statistics start from the stored summary and follow the program's name
   - Hot reloading with graceful shutdowns

3. **Program Package** (`pkg/program/`) - Individual process execution:
   - `Program` interface - Manages single external processes
   - I/O handling with buffers, file redirection, and pipes
   - Resource metrics sampled per run over the process group (`metrics.go`, `process_metrics_*.go`)
   - Process states: not started, running, finished, error, cancelled
   - Graceful shutdown with SIGTERM/SIGKILL fallback

4. **SQLite storage** (`pkg/storage/sqlite/`) - Public `Storage` that survives restarts:
   - Only `internal/server` imports it. The desktop app must not link the driver, so it and other clients import `internal/api`, never `internal/server`
   - Raise `layoutVersion` and add a migration with the first layout change (ADR-0023)

5. **Logger Package** (`pkg/logger/`) - Public logging interface:
   - `Logger` interface - Defines the logging contract for Meeseeks
   - Provides structured logging with Debug, Info, Warn, Error, and Fatal levels
   - Used throughout the codebase for consistent logging behavior

6. **Internal Components**:
   - `internal/config/` - YAML/JSON configuration parsing
   - `internal/server/` - Unix socket daemon server
   - `internal/api/` - Unix socket client for the daemon, used by the CLI, TUI and desktop app
   - `internal/instancelock/` - The kernel-held lock that keeps one daemon per config directory (ADR-0013)
   - `internal/login/` - Platform-specific start-at-login: launchd on macOS, systemd on Linux, Task Scheduler on Windows (ADR-0018)
   - `internal/logger/` - Internal logging infrastructure
   - `internal/format/` - Rendering of metrics shared by `status` and the TUI
   - `internal/tui/` - Terminal UI built with Bubble Tea
   - `internal/storagetest/` - Rules every `Storage` implementation is tested against

7. **Desktop app** (`gui/`) - Wails v3 macOS app with a plain JS frontend, and a separate Go module (ADR-0024 to ADR-0029):
   - A daemon client over the Unix socket only, like the CLI and TUI
   - The root `go test ./...` and lint skip it. Test it with `make gui-test` and build it with `make gui-build`
   - After changing the root `go.mod`, run `go mod tidy` in `gui/` too, or its build fails
   - After changing a Go method that the frontend calls, run `make gui-bindings` and commit `gui/frontend/bindings/`. CI fails on stale bindings

### Key Architecture Patterns

- **Dual Interface Design**: Both CLI and package interfaces for maximum reusability
- **Process Lifecycle Management**: Complete state tracking from creation to termination
- **Concurrent Execution**: Programs run independently with goroutines and sync primitives
- **Graceful Shutdowns**: SIGTERM with timeout fallback to SIGKILL
- **Hot Reloading**: Configuration changes without losing execution state
- **Memory Management**: Configurable buffer limits with automatic truncation

## Configuration

- Default config directory: `~/.config/meeseeks` (configurable via `MEESEEKS_CONFIG_DIR`)
- The config file is always `<dir>/config.yaml` (ADR-0010). `internal/config` can parse JSON, but no command loads a JSON file
- The optional `storage` block chooses where run records are kept: `type` (`memory` or `sqlite`), `max_age` and `max_records_per_program`. The database is always `<dir>/meeseeks.db`. Changing the block takes a daemon restart
- Programs can have intervals for scheduled execution
- Programs can have initial delays before first execution (via `initial_delay` field)
- Buffer size limits prevent memory issues with verbose programs
- Supports environment variables, custom arguments, and I/O redirection per program

## Platform-specific files

- A real GOOS suffix (`_windows.go`, `_linux.go`, `_darwin_test.go`) constrains the file by name alone. Leave out `//go:build`.
- `_unix` is not a GOOS, so `*_unix.go` and `*_unix_test.go` need `//go:build !windows`, like every existing `_unix` file. `process_group_other.go` and `process_metrics_other.go` (`!windows && !linux && !darwin`) fill in for other Unix systems such as FreeBSD. `pkg/program` does not build on plan9 or wasm.
- A file named only after an OS (`internal/login/darwin.go`) has no suffix, so it keeps its tag.

## Testing

Tests sit beside the source in `_test.go` files. Helpers are in `cmd/meeseeks/test_helpers.go`.

CI runs the full suite on Linux and on `windows-latest`. On Windows, Git for Windows' `usr\bin` is on `PATH`, so tests may call `sh`, `bash`, `sleep`, `echo` and `cat`. Write tests to pass on both:

- Pass paths to `sh -c` scripts as arguments: `` Args("-c", `echo x > "$1"`, "sh", path) ``. sh strips the backslashes of a Windows path written into the script.
- Write newlines in arguments as `\n` escapes for the program to expand, such as `printf`. msys splits an argument at a real newline.
- Poll for a condition with a deadline, like `waitForRuns`, instead of sleeping a fixed time. Processes start slower on Windows.
- When behavior differs by design, such as signals, Unix permission bits or process groups, put the test in a `_unix_test.go` file. Keep a single assertion inline behind `runtime.GOOS` when the rest of the test applies everywhere.

A Windows run where bash prints `fatal error - add_item (...) failed, errno 1` and programs stay `running` comes from an msys runtime race (msys2/msys2-runtime#333), not from meeseeks. The Windows job keeps an idle msys `sleep` running during `go test` to avoid it. Keep that anchor when editing the workflow.

Windows has no signals. A run that fails after meeseeks stopped it reports `cancelled` because the process group records the stop request (`stopRequested`, read by `stoppedByTermination`), not because of an exit signal. See `docs/adr/0008-how-a-run-ends-finished-error-or-cancelled.md`.

A test that needs a feature only some platforms implement, such as resource sampling on Linux, macOS and Windows, skips on the others with `t.Skipf`.

More rules for tests:

- Make timing constants injectable, like `schedulerTick`, instead of sleeping past them.
- Keep Unix socket paths in tests short, such as under `/tmp`. macOS limits a socket path to 104 bytes.
- Before signaling a bash script, wait until its foreground command has started. A SIGTERM sent right after startup is lost.
- In `sh` scripts, give `read` a variable (`read _`). Ubuntu's `sh` is dash, which requires one.
- Run Linux tests in Docker as a non-root user with `--init`. As root, permission tests pass when they should fail. Without an init process, killed descendants stay zombies.

## Process and rendering rules

Rules learned from review. Apply them to any code that tracks processes or draws the TUI:

- A process's identity is its PID plus its start time. PIDs are reused, so key per-process state such as CPU baselines by both, and reset the state when the start time changes.
- One failed read does not mean a process exited. Keep its state through a few missed samples (`metricsBaselineMisses`) before dropping it, or its usage is counted twice when it is read again.
- Timestamp an event where it is observed. The leader's exit is recorded when `awaitLeaderExit` returns, before `awaitDescendants` waits out the grace period, so durations and the running state exclude descendants' cleanup.
- Close the child's pipe ends before the parent's. On Windows, closing a pipe end with a blocked read waits for that read, so output readers need EOF from the closed write ends.
- In the TUI, wrap a text block to the panel width and clip it to the panel height (`lipgloss.NewStyle().Width(w).MaxHeight(h)`) before measuring the room left below it.
- Never signal a process group after its leader is reaped: the OS may have reused the group ID. Keep the leader unreaped while the group can still be signaled (ADR-0004).
- Start programs with `exec.Command`, never `exec.CommandContext`. `processGroup.watchContext` turns a cancelled context into termination, and a pending SIGKILL may only move later (ADR-0007).
- Every field that changes a program's behavior must appear in `Program.String()`. Reload compares `String()` to decide whether a program changed (ADR-0012).
- For a cancellable wait, select on a `time.NewTimer` and `ctx.Done()`, and skip the timer when the delay is 0. With `time.After(0)` both cases are ready at once, so cancellation wins only half the time.

## Workflow

- Review changes with the project's `reviewer` agent. Ask before using a different one.
- Check commands in docs exactly as written, not retyped copies.
- For a bug that only shows on CI, push the failing test first, or turn the fix off, and see it fail before shipping the fix.
- Keep unrelated fixes, such as flaky tests, in their own PRs.
- Open a GitHub issue for each review finding left unfixed.
- Add no compatibility code for older daemons or file formats (ADR-0023). The run record database is the exception: a layout change needs a migration.

## Key Files for Understanding

- `cmd/meeseeks/main.go` - CLI entry point and command routing
- `pkg/meeseeks/meeseek.go` - Main process manager implementation
- `pkg/program/program.go` - Individual program execution engine
- `pkg/logger/logger.go` - Public logging interface definition
- `pkg/storage/storage.go` - Run records and the public storage interface
- `internal/config/config.go` - Configuration structure and validation
- `internal/server/server.go` - Daemon mode Unix socket server
- `internal/api/client.go` - Unix socket client for daemon communication

## Agent skills

### Issue tracker

Issues tracked in GitHub Issues on GustavoCaso/meeseeks via `gh`. See `docs/agents/issue-tracker.md`.

### Triage labels

Default five-role vocabulary: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: root `GLOSSARY.md` + `docs/adr/`. See `docs/agents/domain.md`. Read the ADRs that touch an area before changing how processes are started, stopped or recovered.
