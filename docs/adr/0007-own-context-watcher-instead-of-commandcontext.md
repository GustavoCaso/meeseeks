# Watch the run context ourselves instead of using `exec.CommandContext`

Programs start with `exec.Command`, and a meeseeks watcher turns a cancelled context into termination. `exec.CommandContext` force-kills the leader a fixed `WaitDelay` after cancellation, whatever kill deadline meeseeks has set. That broke `reload -timeout 60s`: the context was cancelled first and the program died at the default 10s. The pending SIGKILL can only move later, never earlier, and a second termination never resends SIGTERM. So a later `Shutdown(30s)` extends an earlier `Shutdown(1s)`.

**Considered Options**: a single authoritative `Shutdown` that later callers join; a public "shutting down" state (`Start`, `Send` and `CloseStdin` check `StateRunning`, so `Start` could launch a second copy); returning an error to a second caller. All were deferred as more complicated, so revisiting single-shutdown semantics later is possible.
