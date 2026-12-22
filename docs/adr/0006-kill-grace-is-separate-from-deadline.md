# `kill_grace` is a per-program setting, separate from `deadline`

`deadline` decides when termination starts. `kill_grace` decides how long cleanup gets between SIGTERM and SIGKILL. A backup script whose trap needs 30 seconds after SIGTERM cannot be served by one value. `kill_grace` defaults to 10s, the same as `docker stop`. It applies even when no deadline is set. When set explicitly, it is also a floor for the `stop` and `reload` timeouts, so a 5s `stop` cannot cut short a 30s cleanup. The 10s default is not a floor: without `kill_grace`, `stop` and `reload` use their own timeout.

**Considered Options**: a fixed 10s (too short for backups); a fixed 30s with no setting (a program that ignores SIGTERM would wait 30s before each retry); dropping `kill_grace` because `deadline` exists.

**Consequences**: `kill_grace` is part of the program's identity for reload (ADR-0012), so changing it restarts the program. Its statistics follow its name and are kept (ADR-0030).
