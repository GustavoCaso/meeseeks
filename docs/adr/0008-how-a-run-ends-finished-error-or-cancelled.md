# How a run ends: `finished`, `error` or `cancelled`

A run that exits 0 without its context ending is `finished`. A run whose context ended (deadline or cancellation) is `error` even if its cleanup exits 0, so a missed deadline still counts as a failure and triggers retries. Any other failed exit is `cancelled` if the group was terminated and `error` otherwise. "Terminated" is decided per platform. On Unix it means the leader died from a signal. Windows has no signals, so it means meeseeks had asked for the stop (`stopRequested`).

**Consequences**: the same program can end differently by platform. A program that handles CTRL_BREAK/SIGTERM and exits 1 is `cancelled` on Windows but `error` on Unix. A deadline hit is `cancelled` when SIGTERM kills the program and `error` when its trap exits cleanly. `Shutdown`'s forced kill marks the run `error`. These cases were reviewed and kept as they are. Callbacks see the final state in `MEESEEKS_STATUS`.
