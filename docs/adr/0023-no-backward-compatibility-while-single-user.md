# No backward compatibility while meeseeks has one user

meeseeks has a single user, so protocol and on-disk format changes do not carry compatibility code for older daemons or files. Upgrades are manual: run the old `meeseeks exit`, install the new version, then `start-at-login disable` and `enable`. The legacy-daemon detection and PID-file fallback written for the `/shutdown` change (ADR-0014) were removed for this reason. Revisit this once other people run meeseeks.
