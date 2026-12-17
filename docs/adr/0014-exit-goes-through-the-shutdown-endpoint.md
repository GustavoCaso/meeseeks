# `meeseeks exit` goes through a `/shutdown` socket endpoint

`exit` asks the daemon to stop over its socket rather than reading a PID file and sending SIGTERM. That path never worked on Windows, where Go can only `Kill`, and it missed daemons run by a service manager, because only detached mode wrote the PID file. The handler only flags the request, and the daemon's owner calls `Stop`, because a handler cannot wait for its own server to shut down. The client then waits for the instance lock (ADR-0013) to be released.
