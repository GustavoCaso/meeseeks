# Config location is set only by `MEESEEKS_CONFIG_DIR`

No command has a `-config` flag. The config is always `<dir>/config.yaml`, and the directory is `MEESEEKS_CONFIG_DIR` (default `~/.config/meeseeks`). The daemon commands already find the socket, lock and pid file through that variable. A per-command flag could point `start` at a config that the other commands' socket lookup would never find. One control point keeps them in agreement. The start-at-login service files pass only `<exe> start`.

**Considered Options**: `-config` on every command; `-config` only on `tui` and `start-at-login enable`.

**Consequences**: apps opened from Finder don't inherit the shell's environment, so the desktop app falls back to the value saved in the launch agent (ADR-0029).
