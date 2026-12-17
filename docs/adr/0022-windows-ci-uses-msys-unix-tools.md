# Windows CI runs the test suite with Git for Windows' Unix tools

The whole suite runs on `windows-latest` with Git for Windows' `usr\bin` first on `PATH`, so tests keep calling `sh`, `bash`, `sleep`, `echo` and `cat` instead of being rewritten per OS. Tests are written to be portable: paths are passed as arguments, newlines as `\n` escapes, and conditions are polled with a deadline. The cost is an msys runtime race (msys2/msys2-runtime#333), avoided by keeping an idle msys `sleep` running during `go test`.

**Considered Options**: rewriting the tests in Go or behind per-OS helpers; running only Windows-specific tests or only build and vet (superseded); Wine as a local Windows check (rejected for now).
