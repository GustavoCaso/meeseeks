# Reload applies a diff, keyed on `Program.String()`

Reload touches only new, changed and removed programs. Unchanged programs keep running and keep their statistics, and finished or stopped programs are not rerun unless their config changed. "Changed" means `Program.String()` differs, so every behavior-relevant field (env, files, deadline, buffer limit, `kill_grace`) must appear in `String()`, or a reload silently keeps a stale program. A replaced supervision's results never reach the new version's statistics.

**Amended by ADR-0030**: run records follow the program's name, so a changed program keeps its history and totals. A run cut short by the reload is recorded as interrupted and counts as neither success nor failure.

**Considered Options**: restarting every program on reload (the old behavior); comparing fields directly instead of the string form (suggested, not adopted; `String()` quotes list entries instead, so that `["a, b"]` and `["a", "b"]` differ).
