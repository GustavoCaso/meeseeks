# Terminate a program as a whole process group

Each program runs in its own process group, and every termination (deadline, `stop`, reload, daemon shutdown) sends SIGTERM to the whole group, then SIGKILL once the kill grace runs out. Signaling only the leader let descendants such as `rsync` or `ssh` hold the output pipes open, which left the program `running` forever. A bash `trap` also runs only after its foreground child ends, so the child has to receive SIGTERM too.

**Considered Options**: signaling only the leader's PID, which was the original behavior and caused the incident.

**Consequences**: descendants that call `setsid` or `setpgid` leave the group and escape termination. Windows has no POSIX groups; see ADR-0003.
