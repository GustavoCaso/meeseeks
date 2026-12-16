# Windows: a Job Object stands in for the process group

Windows has no POSIX process groups, so each run gets its own Job Object, which can reliably kill the whole tree. The process starts with `CREATE_SUSPENDED`, joins the job and is then resumed, so no child can be spawned before the process is in the job. Go's `os/exec` throws away the thread handle, so resuming means walking the process's threads with a Toolhelp snapshot and calling `ResumeThread` on each. If resuming fails, the run fails and the process is killed. For a graceful stop, meeseeks sends CTRL_BREAK to a console process group started with `CREATE_NEW_PROCESS_GROUP`, but only as a best effort.

**Considered Options**: killing only the main process (the first version, which let descendants survive); assigning the job after start (a child could escape in the gap).

**Consequences**: CTRL_BREAK needs a shared console. Under the detached daemon there is none, so `kill_grace` has no effect and the tree is killed at once.
