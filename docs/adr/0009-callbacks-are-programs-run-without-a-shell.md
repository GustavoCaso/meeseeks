# Callbacks are programs, run without a shell

`on_success_callback` and `on_failure_callback` are commands run as their own `program` instances. They inherit env handling, deadline machinery and logging, which removed the separate shell-exec code. They run on the parent run's context with a fixed 1-minute deadline. They receive `MEESEEKS_PROGRAM`, `MEESEEKS_STATUS` (the state name: `finished`, `error` or `cancelled`) and, on failure, `MEESEEKS_ERROR`.

**Considered Options**: shell-string callbacks (`callback_shell`/`callback_args`); Go func callbacks in `pkg/program`.

**Consequences**: there is no implicit `sh -c`, so shell features need explicit wrapping. Package users lost in-process Go callbacks, which was a breaking API change. `MEESEEKS_STATUS` used to send `success`/`failure`. Callbacks do not inherit the parent's `kill_grace`.
