# Meeseeks

<div align="center">
  <img src="https://raw.githubusercontent.com/GustavoCaso/meeseeks/refs/heads/main/images/logo.png" alt="Meeseeks Logo" width="60%" height="auto">
</div>

[![Go Report Card](https://goreportcard.com/badge/github.com/GustavoCaso/meeseeks)](https://goreportcard.com/report/github.com/GustavoCaso/meeseeks)
[![MIT License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/GustavoCaso/meeseeks)](https://golang.org/)

A simple and lightweight process manager for Go applications. Meeseeks can be used both as a standalone CLI tool for managing processes and as a reusable Go package for embedding process management into your applications.

## Features

- **Dual Usage**: CLI tool and Go package
- **Process Management**: Start, stop, and monitor multiple processes
- **Daemon Mode**: Run processes in the background with Docker Compose-like commands
- **Auto-Start at Login**: Cross-platform service management for macOS, Linux, and Windows
- **Configuration File**: One YAML file, reloaded without restarting unchanged programs
- **Scheduled Execution**: Run processes at intervals
- **Automatic Retries**: Configurable retry count and delay for failed processes
- **Execution Deadlines**: Kill programs that exceed a configured duration
- **Real-time Monitoring**: Process status, logs, statistics, and CPU and memory usage
- **Output Redirection**: Capture or redirect stdout/stderr
- **Run Records**: Keep statistics in memory or in a SQLite database that survives restarts
- **Graceful Shutdown**: Context-based cancellation and signal handling
- **Security-First**: Input validation, privilege minimization, and secure defaults

## Installation

### As a CLI Tool

Download from [releases](https://github.com/GustavoCaso/meeseeks/releases).
Set `VERSION` to the release you want, without the leading `v`. Each snippet
checks the download against the release's `checksums.txt` before installing.

> [!IMPORTANT]
> `meeseeks start-at-login enable` records the path of the binary it runs
> from. Install meeseeks first, then enable it. If you move the binary, run
> `start-at-login disable` and `enable` again.

**macOS**

```bash
brew install --cask gustavocaso/tap/meeseeks
```

**Debian / Ubuntu**

```bash
VERSION=0.2.4 FILE=meeseeks_${VERSION}_$(dpkg --print-architecture).deb
URL=https://github.com/GustavoCaso/meeseeks/releases/download/v$VERSION
curl -fLO "$URL/$FILE" -fLO "$URL/checksums.txt"
grep " $FILE\$" checksums.txt | sha256sum -c && sudo apt install "./$FILE"
```

**Fedora / RHEL**

```bash
VERSION=0.2.4 FILE=meeseeks-${VERSION}-1.$(uname -m).rpm
URL=https://github.com/GustavoCaso/meeseeks/releases/download/v$VERSION
curl -fLO "$URL/$FILE" -fLO "$URL/checksums.txt"
grep " $FILE\$" checksums.txt | sha256sum -c && sudo dnf install "./$FILE"
```

Packages install `/usr/bin/meeseeks`. Upgrade by installing a newer package.

**Other Linux (binary)**

For other distributions, installs without root, or containers. Use `arm64`
in place of `amd64` on ARM.

```bash
VERSION=0.2.4 FILE=meeseeks_v${VERSION}_linux-amd64
URL=https://github.com/GustavoCaso/meeseeks/releases/download/v$VERSION
curl -fLO "$URL/$FILE" -fLO "$URL/checksums.txt"
grep " $FILE\$" checksums.txt | sha256sum -c && install -Dm755 "$FILE" ~/.local/bin/meeseeks
```

`~/.local/bin` must be on your `PATH`. Upgrade by repeating the steps; the path
stays the same.

**Windows (PowerShell)**

```powershell
$Version = "0.2.4"; $File = "meeseeks_v${Version}_windows-amd64.exe"
$Url = "https://github.com/GustavoCaso/meeseeks/releases/download/v$Version"
$Dir = "$env:LOCALAPPDATA\Programs\meeseeks"
New-Item -ItemType Directory -Force $Dir | Out-Null
Invoke-WebRequest "$Url/$File" -OutFile "$Dir\meeseeks.exe"
Invoke-WebRequest "$Url/checksums.txt" -OutFile "$Dir\checksums.txt"
$Expected = (Select-String -Path "$Dir\checksums.txt" -Pattern " $File$").Line.Split(" ")[0]
if ((Get-FileHash "$Dir\meeseeks.exe").Hash -ne $Expected) { Remove-Item "$Dir\meeseeks.exe"; throw "checksum mismatch" }
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$Dir", "User")
```

Open a new terminal to pick up the `PATH` change. The binary is not
code-signed, so SmartScreen may warn on first run.

**From source**

```bash
go install github.com/GustavoCaso/meeseeks/cmd/meeseeks@latest
```

### Desktop app (macOS)

`Meeseeks.app` is a menu bar client for the daemon. It is not part of the
releases yet, so build it from a clone of this repository. You need macOS 12 or
later, Go and the Xcode command line tools:

```bash
make gui-install   # builds a universal Meeseeks.app into ~/Applications
```

Install the CLI too: the app talks to its daemon. The app uses
`MEESEEKS_CONFIG_DIR` when it is set; otherwise it uses the directory saved in
the launch agent by `meeseeks start-at-login enable`, then `~/.config/meeseeks`.
Remove the app with `make gui-uninstall`.

### As a Go Package

```bash
go get github.com/GustavoCaso/meeseeks
```

For more information, see the [meeseeks documentation](https://pkg.go.dev/github.com/GustavoCaso/meeseeks/pkg).

### Go Package Usage

```go
package main

import (
    "context"
    "fmt"
    "time"

    "github.com/GustavoCaso/meeseeks/pkg/meeseeks"
    "github.com/GustavoCaso/meeseeks/pkg/program"
)

func main() {
    // Create a new meeseeks instance
    m := meeseeks.New()
    
    // Add programs
    webServer := program.New("web-server", "python", 
        program.Args("-m", "http.server", "8080"),
        program.BufferSizeLimit(3*1024*1024), // 3MB
    )
    
    healthCheck := program.New("health-check", "curl", 
        program.Args("http://localhost:8080"),
        program.Interval(30*time.Second),
    )

    m.AddProgram(webServer)
    m.AddProgram(healthCheck)

    // Start all programs
    ctx := context.Background()
    m.Start(ctx)

    // Wait for completion or cancellation
    m.Wait(ctx)
    
    // Print statistics
    for _, stat := range m.Statistics() {
        fmt.Printf("Program: %s, Successful: %d, Failed: %d\n",
            stat.ProgramName, stat.Successful, stat.Failed)
    }
}
```

#### Real-time Log Streaming

Subscribe to program logs in real-time using `SubscribeLogs()`:

```go
package main

import (
    "context"
    "fmt"
    "os"

    "github.com/GustavoCaso/meeseeks/pkg/program"
)

func main() {
    // Create a program
    p := program.New("web-server", "python",
        program.Args("-m", "http.server", "8080"),
        program.Async(),
    )

    // Subscribe to logs before starting
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()

    logCh := p.SubscribeLogs(ctx, true) // true also sends the output captured so far

    // Process logs in a separate goroutine
    go func() {
        for log := range logCh {
            if log.IsError {
                fmt.Fprintf(os.Stderr, "[ERROR] %s\n", log.Message)
            } else {
                fmt.Fprintf(os.Stdout, "[OUTPUT] %s\n", log.Message)
            }
        }
    }()

    // Start the program
    done, err := p.Start(context.Background())
    if err != nil {
        fmt.Printf("Failed to start: %v\n", err)
        return
    }

    // Wait for program to finish (logs continue streaming)
    <-done

    // Cancel context to stop log subscription
    cancel()
}
```

#### Storing Run Records

A Meeseek writes one run record for each completed run, including each retry and each launch that failed to start. By default it keeps in memory only what statistics need: each program's totals and last record. To keep every record across restarts, use the SQLite storage, which needs no cgo:

```go
db, err := sqlite.Open(ctx, "meeseeks.db", storage.Limits{
    MaxAge:               90 * 24 * time.Hour, // 0 means no limit
    MaxRecordsPerProgram: 10000,               // 0 means no limit
})
if err != nil {
    return err
}
defer db.Close() // After m.Shutdown has returned

m := meeseeks.New(meeseeks.WithStorage(db))
```

The package is `github.com/GustavoCaso/meeseeks/pkg/storage/sqlite`. Its driver is compiled in only if you import it. For another database, implement the `Storage` interface from `github.com/GustavoCaso/meeseeks/pkg/storage`, and test it with `storage.AssertStorageLogic`. A failing storage loses run records, and a slow one delays only the program whose run is being stored, by at most 10 seconds.

#### Program Options

When using Meeseeks as a Go package, you can configure programs with various options:

```go
program.New("name", "command",
    program.Args("arg1", "arg2"),           // Command arguments
    program.Envs("VAR=value"),              // Environment variables
    program.KeepStdinOpen(),                // Keep stdin open
    program.Stdout(file),                   // Redirect stdout
    program.Stderr(file),                   // Redirect stderr
    program.StdoutFile("/path/to/out.log"), // Redirect stdout to a file by path
    program.StderrFile("/path/to/err.log"), // Redirect stderr to a file by path
    program.Stdin(reader),                  // Provide stdin input
    program.BufferSizeLimit(1024 * 1024),   // Limit output buffers (1MB)
    program.Interval(30*time.Second),       // Interval. Useful when used with meeseeks package
    program.InitialDelay(5*time.Second),    // Wait before first execution
    program.RetryCount(3),                  // Retry up to 3 times on failure
    program.RetryDelay(5*time.Second),      // Wait 5 seconds between retries
    program.Deadline(5*time.Minute),        // Kill program if it runs longer than deadline
    program.KillGrace(30*time.Second),      // Time between SIGTERM and SIGKILL
    program.Async(),                        // Start returns without waiting for completion
    program.OnSuccess(&program.Callback{
      Command: "echo", 
      Args: []string{"success"},
    }), // Callback invoked when execution succeeds
    program.OnFailure(
      &program.Callback{
        Command: "echo", 
        Args: []string{"failure"},
    }), // Callback invoked when execution fails
)
```

### CLI Usage

#### Configuration

##### Environment Variable

Meeseeks uses a single environment variable to simplify configuration:

| Variable | Default | Description |
|----------|---------|-------------|
| `MEESEEKS_CONFIG_DIR` | `~/.config/meeseeks` | Base directory for all configuration and runtime files |

When `MEESEEKS_CONFIG_DIR` is set, all meeseeks files are placed in this directory:
- `config.yaml` - Default configuration file
- `meeseeks.sock` - Unix socket for daemon IPC  
- `meeseeks.pid` - PID file for process tracking
- `meeseeks.log` - Daemon internal log file
- `meeseeks.db` - Run records, with `storage.type: sqlite`

**Create a configuration file** (`${MEESEEKS_CONFIG_DIR}/config.yaml`):

```yaml
programs:
  - name: "web-server"
    command: "python"
    args: ["-m", "http.server", "8080"]
    
  - name: "health-check"
    command: "curl"
    args: ["http://localhost:8080"]
    interval: "30s"
```

**Start in detached mode**:

```bash
meeseeks start -d
```

The daemon uses `config.yaml` from `${MEESEEKS_CONFIG_DIR}` (defaults to `~/.config/meeseeks/`). Set `MEESEEKS_CONFIG_DIR` to use a different directory.

**Check status**:

```bash
meeseeks status # Status of all programs
meeseeks status web-server  # Status of a single program
meeseeks status -f json web-server # Status of a single program with json output
```

`status` shows each running program's PID, uptime, CPU and memory, and the exit code of its last completed process. A dash means the value is not available. The TUI and the JSON output (under `metrics`) add CPU time, peak memory, thread count, the process hierarchy with per-process usage, and the start time, duration, CPU time and peak memory, processes and threads of the last process. When a program is not running, the TUI shows its last process in full. JSON durations are in nanoseconds.

- Usage is sampled shortly after launch and then every 3 seconds, so a run shorter than 250ms reports no CPU percentage or memory.
- CPU and memory cover the program and the children in its process group (its Job Object on Windows). 100% CPU is one fully used core. Memory is resident memory, and pages shared between processes are counted once per process.
- Usage is available on Linux, macOS and Windows.
- On Linux and macOS, the exit code is `-1` when a signal ended the process. Windows has no signals, so a stopped process reports its exit status there.

`SUCCESS`, `FAILED` and `RETRIES` count every run of the program, including runs of earlier versions of its configuration. Each retry is a run of its own, so two failed runs followed by a successful one show 1 success, 2 failures and 2 retries. A run cut short by `stop`, `reload` or `exit` counts as neither a success nor a failure, but one that missed its deadline is a failure. With the [SQLite storage](#storage), the counts and the last exit survive a daemon restart.

**Run particular program**

```bash
meeseeks run health-check
meeseeks run -f health-check # Run and print logs in real-time
```

**View logs**:

```bash
meeseeks logs web-server
meeseeks logs -f web-server # Get logs in real-time
```

**Stop a program**:

```bash
meeseeks stop web-server               # Stop a program
meeseeks stop -timeout 30s web-server  # Wait up to 30s before killing it (default 5s)
```

**Stop the daemon and all its programs**:

```bash
meeseeks exit
```

**Launch interactive TUI**:

```bash
meeseeks tui
```

<div align="center">
  <img src="https://raw.githubusercontent.com/GustavoCaso/meeseeks/refs/heads/main/images/tui_programs.png" alt="TUI Programs Tab" width="80%">
  <p><em>Programs tab - View and control running programs</em></p>
</div>

<div align="center">
  <img src="https://raw.githubusercontent.com/GustavoCaso/meeseeks/refs/heads/main/images/tui_logs.png" alt="TUI Logs Tab" width="80%">
  <p><em>Logs view - View program output in real-time</em></p>
</div>

The TUI provides two tabs:
- **Programs** - Detailed view with start/stop/restart controls and access to logs
- **Config** - YAML editor with save and reload options

Key bindings:
- `Tab` / `Shift+Tab` - Switch tabs
- `↑/↓`               - Select a program
- `s` / `x` / `r`     - Start, stop or restart the selected program
- `l`                 - Show its logs. There, `/` searches, `f` follows and `Esc` goes back
- `j/k`               - Scroll the logs, the config, or a process hierarchy that does not fit
- `e` / `s`           - In the Config tab, edit (`Esc` ends editing), then save and reload
- `q`                 - Quit

**Desktop app (macOS)**

The `gui/` directory contains a menu bar app that talks to the daemon. It is not released yet; see [Installation](#desktop-app-macos) to build it from source.

- Live CPU and memory charts, the process tree and the last exit of every program
- Start, stop, restart or run programs now, and follow their logs
- Edit a program with a form, add or delete programs, or edit `config.yaml` directly. Saving validates the file, keeps your comments outside the edited program, and reloads the daemon so only changed programs restart
- See whether the daemon is running (PID), reload it, stop it, or restart it. Start uses the launch agent, so install it once with `meeseeks start-at-login enable`

**Reload configuration changes**

```bash
meeseeks reload
```

**Configure auto-start at login**:

```bash
meeseeks start-at-login enable
meeseeks start-at-login status
meeseeks start-at-login disable
```

The `start-at-login` commands are identical across platforms, but each one is
implemented with the native mechanism for that operating system:

| Platform | Mechanism | Definition location | Restart on crash | Requirements |
| --- | --- | --- | --- | --- |
| **macOS** | `launchd` per-user LaunchAgent | `~/Library/LaunchAgents/com.meeseeks.plist` | `KeepAlive` (`SuccessfulExit=false`) | none (built in) |
| **Linux** | `systemd` **user** service | `~/.config/systemd/user/meeseeks.service` | `Restart=on-failure` | `systemd` (`systemctl` on `PATH`) |
| **Windows** | Task Scheduler logon task | `%LOCALAPPDATA%\meeseeks\meeseeks-task.xml` | `RestartOnFailure` | none (built in) |

Notes:

- **All three run per user** — they start when *you* log in and do not require
  root/administrator privileges. They do not run at boot before login.
- **Restart on crash** is enabled everywhere for parity: if the daemon fails
  it is restarted automatically. A clean `meeseeks exit` keeps it stopped until
  your next login. Services enabled by an older version keep their previous
  restart policy until you run `start-at-login disable` and then `enable`.
- **Linux requires systemd.** On a host without it (e.g. some minimal or
  container images), `enable`/`disable`/`status` return a clear
  `systemd is required` error rather than failing obscurely.
- **`MEESEEKS_CONFIG_DIR`** is passed to the daemon on macOS and Linux via the
  service definition. On Windows, Task Scheduler has no per-task environment
  block, so configure `MEESEEKS_CONFIG_DIR` as a user/system environment variable (or rely on the default `~/.config/meeseeks`).
- **The service runs the binary at the path where you ran `enable`.** Upgrading
  in place (a newer `.deb`/`.rpm`, or a new binary written over the old one)
  keeps it working; restart the daemon to pick up the new version. If you move
  or delete the binary, or switch install methods (e.g. from a downloaded
  binary to the `.deb`), run `meeseeks start-at-login disable` and then
  `enable` from the new binary.

### Configuration Schema

The configuration is always read from `${MEESEEKS_CONFIG_DIR}/config.yaml`.

```yaml
storage:                                # Optional: Where run records are kept
  type: "sqlite"                        # Optional: "memory" (default) or "sqlite"
  max_age: "2160h"                      # Optional: Delete records older than this ("0" for no limit)
  max_records_per_program: 10000        # Optional: Keep at most this many records per program (0 for no limit)
programs:
  - name: "unique-program-name"         # Required: Unique identifier
    command: "executable"               # Required: Command to run
    args: ["arg1", "arg2"]              # Optional: Command arguments
    env: ["VAR=value"]                  # Optional: Environment variables
    interval: "30s"                     # Optional: Run every interval (e.g., "1m", "30s")
    initial_delay: "5s"                 # Optional: Wait before first execution (e.g., "1m", "30s")
    retry_count: 3                      # Optional: Number of times to retry on failure (default: 0)
    retry_delay: "5s"                   # Optional: Delay between retries (e.g., "5s", "1m")
    deadline: "5m"                      # Optional: Kill program if it exceeds this duration (e.g., "5m", "1h")
    kill_grace: "30s"                   # Optional: Time between SIGTERM and SIGKILL for the process group (default: 10s on deadline)
    keep_stdin_open: true               # Optional: Keep stdin open for input (default: false)
    stdout: "/path/to/stdout.log"       # Optional: Redirect stdout to file
    stderr: "/path/to/stderr.log"       # Optional: Redirect stderr to file
    buffer_size_limit: "1MB"            # Optional: Limit memory usage for output buffers
    on_success_callback: "notify"       # Optional: Executable run when program succeeds
    on_success_callback_args: ["done"]  # Optional: Arguments for the success callback
    on_failure_callback: "notify"       # Optional: Executable run when program fails
    on_failure_callback_args: ["fail"]  # Optional: Arguments for the failure callback
```

On Windows, programs run in a Job Object so termination covers their process tree. `kill_grace` applies only when meeseeks shares a console with the program, where it sends `CTRL_BREAK`. Under the detached daemon no graceful signal exists, so the tree is killed immediately.

Only one daemon can run per config directory. If the daemon crashes, the next start stops the programs it left running, honoring each program's `kill_grace`, and then launches them again. If one of them cannot be stopped, the daemon refuses to start rather than run a second copy, and its error names the process to stop.

Callbacks are executed directly (not through a shell), so `on_success_callback` must be an executable and its arguments go in `on_success_callback_args`. To use shell features like pipes or variable expansion, invoke a shell explicitly: `on_success_callback: "sh"` with `on_success_callback_args: ["-c", "echo done >> /tmp/log"]`. Callbacks receive `MEESEEKS_PROGRAM`, `MEESEEKS_STATUS`, and (for failures) `MEESEEKS_ERROR` environment variables, and are killed if they run longer than one minute.

Example: send an email when a program fails using a dedicated script (requires `mail`/`mailx` installed):

```yaml
programs:
  - name: "nightly-backup"
    command: "sh"
    args: ["-c", "./scripts/backup.sh"]
    retry_count: 2
    retry_delay: "30s"
    on_failure_callback: "./scripts/on-failure-email.sh"
```

`./scripts/on-failure-email.sh`:

```bash
#!/usr/bin/env sh

printf 'Program: %s\nStatus: %s\nError: %s\n' \
  "$MEESEEKS_PROGRAM" \
  "$MEESEEKS_STATUS" \
  "$MEESEEKS_ERROR" \
  | mail -s "[meeseeks] ${MEESEEKS_PROGRAM} failed" ops@example.com
```

### Storage

The daemon keeps a run record of every completed run: when it started, how long it took, how it ended, which retry it was, and the CPU time and memory it used. It does not keep the run's output. The `storage` block chooses where:

| `type` | Records last | Default `max_age` | Default `max_records_per_program` |
| --- | --- | --- | --- |
| `memory` (default) | until the daemon stops | no limit | 1000 |
| `sqlite` | across restarts, in `${MEESEEKS_CONFIG_DIR}/meeseeks.db` | `2160h` (90 days) | no limit |

- Whichever limit is reached first deletes records. `0` means no limit. `max_age` counts from the end of a run. `max_records_per_program` keeps the records stored last, even if the system clock was ahead when older ones were written. Each program's last record is kept whatever its age, so its last exit survives.
- Deleting records never lowers a program's counts in `status`.
- Records belong to the program's name, so they survive a change to its configuration. Records of a removed program are kept but not shown, and return if you add the program back.
- Run records do not affect schedules: an interval program still runs once when the daemon starts.
- Changing `storage` takes a daemon restart: `meeseeks exit`, then `meeseeks start -d`. `reload` only logs a warning.
- If the database cannot be opened, for example because it is corrupted or was written by a newer meeseeks, the daemon logs an error, keeps running your programs, and keeps records in memory until it is restarted. To fix it, run `meeseeks exit`, move `meeseeks.db` aside, and start meeseeks again. If another program holds a lock on the database or meeseeks may not access it, leave the file in place: release the lock or fix the access, run `meeseeks exit`, and start meeseeks again. If writing a record fails, that record is lost and a warning is logged.

### Buffer Size Limits

Control memory usage by limiting output buffer sizes. When the limit is reached, older output is discarded and a truncation message is added.

**Valid formats:** `512B`, `2KB`, `1MB`, `1GB`, `1TB`
**Default:** Unlimited (if not specified)
**Recommended:** `1MB` for most applications

## Example Configurations

### Web Application with Monitoring

```yaml
programs:
  - name: "api-server"
    command: "go"
    args: ["run", "main.go"]
    env: ["PORT=8080", "ENV=production"]
    stdout: "/var/log/api.log"
    stderr: "/var/log/api.error.log"
    
  - name: "health-monitor"
    command: "curl"
    args: ["-f", "http://localhost:8080/health"]
    interval: "60s"
    
  - name: "log-rotator"
    command: "logrotate"
    args: ["/etc/logrotate.conf"]
    interval: "24h"
```

## Contributing

1. Fork the repository
2. Create a feature branch
3. Make your changes
4. Add tests if applicable. Ensure test are passing `make test`
5. Run linting: `make lint`
6. Submit a pull request

## License

MIT License - see LICENSE file for details.
