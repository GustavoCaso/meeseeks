# Each start of a program gets its own supervision

A supervision covers one start of a program: its initial delay, run, retries and schedule loop, with its own stop signal. A program can have several at once, such as a scheduled one and a manual `run`, so the registry maps a name to a list. A stop closes the supervision's stop signal, then calls `Shutdown(timeout)`, then cancels the context. Cancelling first would apply `kill_grace` in place of the timeout `stop` was given.

**Considered Options**: name-keyed stop channels for scheduled programs only (the old design, in which a reload let the old scheduler delete the new one's channel, and retries and `initial_delay` could not be stopped); one supervisor per program, with a manual run sent to it as a request (possible later direction).

**Consequences**: concurrent supervisions of one program can still collide and inflate the `Failed` and `Retries` counts.

**Amended by ADR-0030**: each run reports its own result, so concurrent supervisions no longer inflate the counts. A launch refused because the program is already running leaves no run record.
