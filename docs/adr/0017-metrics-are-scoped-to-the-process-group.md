# Resource metrics cover the whole process group

CPU, memory and process counts cover the leader and every process in its group (the Job Object on Windows), so children of `sh -c` are counted and processes that start their own group are not. Linux has no call that lists a group's members, so the sampler walks `/proc` and calls `Getpgid` before reading `stat`, reading full stats only for members. That made each sample about 11x cheaper while still counting the children.

**Considered Options**: reading only the leader's stat (misses children); walking `/proc/<pid>/task/*/children` (needs `CONFIG_PROC_CHILDREN` and misses reparented children); one cgroup per program (needs delegated cgroup v2 permissions); `/proc/self` (measures the daemon). A single shared scan per interval was deferred.
