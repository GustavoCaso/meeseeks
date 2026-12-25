# No backward compatibility while meeseeks has one user

meeseeks has a single user, so protocol and on-disk format changes do not carry compatibility code for older daemons or files. Upgrades are manual: run the old `meeseeks exit`, install the new version, then `start-at-login disable` and `enable`. The legacy-daemon detection and PID-file fallback written for the `/shutdown` change (ADR-0014) were removed for this reason. Revisit this once other people run meeseeks.

**Exception**: the run record database (ADR-0030) holds history worth keeping across upgrades. It stores an application ID, which tells it apart from other SQLite files, and a layout version from the start, and the first change to the layout must come with a migration. A database with a newer version than the daemon understands is handled like one that cannot be opened.
