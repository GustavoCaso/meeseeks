# Meeseeks is per-user only

meeseeks runs as the logged-in user: one daemon per user and config directory, with user-level login services. Its control socket has no authentication. A system-wide mode would run as root or `SYSTEM` and manage programs for others, so it must wait until the socket has authentication and the daemon can drop privileges for each program.
