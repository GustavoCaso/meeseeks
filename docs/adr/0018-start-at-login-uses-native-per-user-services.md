# Start-at-login uses each OS's native per-user service and restarts only on crash

`start-at-login` registers a launchd LaunchAgent on macOS, a systemd user unit on Linux and a Task Scheduler logon task on Windows. It shells out to the native CLI (`launchctl`, `systemctl`, `schtasks`) with templated files rather than pulling in a Go library. Generating a file is kept separate from installing it, so the generation can be tested without systemd. Every OS restarts the daemon only after a crash: launchd `KeepAlive` with `SuccessfulExit=false`, systemd `Restart=on-failure`, Windows restart-on-failure. A clean `meeseeks exit` therefore keeps the daemon down until the next login. The service records the binary's absolute path (`os.Executable()`).

**Considered Options**: the Registry Run key or the Startup folder on Windows (the logon task is auditable, can restart on failure and opens no console); supporting init systems other than systemd (refused with a clear error instead); always restarting the daemon.

**Consequences**: moving or reinstalling the binary to another path silently breaks auto-start, so installs need a fixed path (ADR-0021). A Windows task cannot set environment variables, so it runs `meeseeks` through `cmd.exe`, which sets `MEESEEKS_CONFIG_DIR` first. Existing installs must `disable` and re-`enable` to pick up service file changes.
