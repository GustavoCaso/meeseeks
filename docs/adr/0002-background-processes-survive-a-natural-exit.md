---
status: accepted
---

# Background processes survive a natural exit

When a program's leader exits on its own, meeseeks closes the group and leaves any background processes it started running. A later deadline or `Shutdown` only stops waiting for their output and never kills them. Only termination (ADR-0001) reaches the whole tree. On Windows the job is deliberately not `KILL_ON_JOB_CLOSE`, so it behaves like Unix.

This is an accepted side effect of the process-group design, not a feature users asked for. It is open to change: killing descendants on a natural exit is a valid future option.
