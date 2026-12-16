# No cgo

Platform code uses `golang.org/x/sys` and raw syscalls, and releases build with `CGO_ENABLED=0`. That keeps every target static and cross-compiled from one Linux runner, and lets the `.deb`/`.rpm` packages declare no dependencies. Where a call has no wrapper, it is made as a raw syscall even if that is deprecated: macOS metrics call `proc_pidinfo` through `SYS_PROC_INFO`, with a commented lint exception.

**Considered Options**: cgo for macOS `libproc` and similar APIs, which would need per-OS build runners and C toolchains.

**Exception**: the desktop app (`gui/`) needs CGO for the system webview. It is a separate module built on a native macOS runner (ADR-0024, ADR-0028), so the CLI and library stay CGO-free.
