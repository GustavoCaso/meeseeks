# Run records live in pluggable storage, in memory or SQLite

Statistics and last exits lived only in the daemon's memory, so a restart erased them and no history existed. Each completed run, including each retry and each launch that failed to start, now produces one run record, written through a small public storage interface in `pkg/storage`. A `Meeseek` created without a storage keeps no records, and its statistics cover only its own lifetime. The interface comes with an in-memory implementation in `pkg/storage/memory`, which is the daemon's default, and a SQLite one in its own public package, so library users can bring their own storage and compile the SQLite driver only if they import it. The daemon chooses with a `storage` block in the config:

```yaml
storage:
  type: sqlite                   # or memory, the default
  max_age: 2160h                 # 0 means no limit
  max_records_per_program: 10000 # 0 means no limit
```

SQLite defaults to a `max_age` of 2160h (90 days) and no record limit, memory to 1000 records per program and no age limit. The database is always `<config dir>/meeseeks.db`. A path setting would let two daemons share one database, against ADR-0013. The driver is `modernc.org/sqlite`, because ADR-0020 rules out cgo.

- **Storage only records; it never drives the schedule.** An interval program still runs once when the daemon starts, however recently it last ran.
- **Losing storage never stops programs.** If the database cannot be opened, the daemon logs the error with the steps to fix it and uses memory until it is restarted. A failed write loses that record and logs a warning.
- **Records follow the program's name**, so they survive a config change. The records of a removed program are kept but not shown.
- **Interrupted runs count as neither success nor failure.** A run that fails because of a stop, reload or exit is marked interrupted when it is recorded. The final state cannot tell these apart, because a missed deadline can also end as `cancelled` and a forced kill as `error` (ADR-0008).
- **Totals are kept apart from records**, so deleting old records never lowers a program's counts.
- **The newest record is the one stored last**, not the one with the latest start. The system clock can be corrected, and records written while it was ahead must not push out newer ones. `max_age` never deletes it, because it holds the program's last exit.
- **Aggregates are computed outside storage**, from records read by program and start time, so a custom implementation stays small.

**Considered Options**: one summary per program in a JSON file (no history to aggregate); storing every resource sample (up to 28,800 a day for each always-running program, with nothing reading them); `ncruces/go-sqlite3` (also cgo-free and with fewer indirect dependencies, but a larger binary); refusing to start when the database fails (programs would stop running over lost statistics); moving the process registry of ADR-0016 into storage (in-memory storage would lose it in the crash it exists for).

**Consequences**: failures that a retry used to hide are now counted. A run in progress when the daemon crashes leaves no record. Changing `storage` takes a daemon restart, and `reload` only logs a warning. Adding a method to the interface later breaks every custom storage, so it includes reading records from the start.
