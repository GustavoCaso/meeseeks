# Daemon shutdown stops programs concurrently and waits for every run

Shutdown calls every program's `Shutdown` in parallel, so the last program does not get SIGTERM only after the earlier ones' kill graces have run out. It then waits, with no time limit, for every supervision, manual run and callback before it releases the instance lock, so a new daemon never starts next to a run the old one still owns. Background processes left by a natural exit are not waited for, and they keep running (ADR-0002). The wait has no limit because every termination path ends in SIGKILL. Callbacks run on the run's context, so a stop also cancels them.

**Considered Options**: a bounded wait on outstanding runs.

**Consequences**: for package users, a `Reload` after `Shutdown` would make `Shutdown` wait on the new runs too.
