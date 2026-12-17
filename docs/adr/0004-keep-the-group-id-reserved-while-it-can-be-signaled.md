# Keep the group ID reserved while the group can still be signaled

A process group's ID is its leader's PID, and the OS can reuse that number once the leader is reaped. To keep a later SIGKILL from hitting an unrelated group that reused the ID, meeseeks does not reap the leader until signaling has ended. Its zombie holds the ID: Linux uses `waitid(WEXITED|WNOWAIT)` and macOS uses a kqueue `EVFILT_PROC`. Once the leader exits naturally or is reaped, the group is closed and never signaled again. Windows reuses a PID once no handle to it remains, so meeseeks keeps its own handle to the leader and polls the job, releasing both handles once the job is empty.

**Considered Options**: checking that the group is still alive before killing it (does not fully prevent reuse); a sentinel process kept in the group.

**Consequences**: platforms other than Linux, macOS and Windows cannot hold the leader unreaped. On Windows, each run that leaves background processes costs two handles and a polling goroutine.
