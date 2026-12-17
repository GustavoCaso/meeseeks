# Linux packages are `.deb` and `.rpm`; Windows gets no package yet

goreleaser builds `.deb` and `.rpm` packages that install to `/usr/bin/meeseeks`. That fixed path survives upgrades, so the path recorded by start-at-login (ADR-0018) keeps working. Plain binaries are still published for other distros, installs without root, containers and scripts. The packages ship no systemd unit, because the user unit that start-at-login writes is the supported way to start the daemon.

**Considered Options**: `apk` (Alpine has no systemd and is mostly used in containers); a system-level systemd unit (conflicts with the user unit); a hosted apt/yum repository (a project of its own); winget (one PR per release); MSIX (experimental in nfpm, needs signing, and its versioned `WindowsApps` path breaks start-at-login). Scoop is still undecided.
