# The desktop app ships as an unsigned universal macOS app, built outside GoReleaser

For now the app is released for macOS only, because its daemon controls depend on `launchctl` (ADR-0027). A `macos-latest` job builds a universal (arm64 plus amd64) `Meeseeks.app` with the `wails3` Taskfile flow, which `make gui-build` also uses. It zips the app and uploads it to the release GoReleaser created for the same tag. GoReleaser cannot build the app itself, because Wails links the webview through CGO and needs a native runner. The app is ad-hoc signed but not notarized: meeseeks has one user, so the Apple Developer fee is not worth paying yet, and Gatekeeper's quarantine flag is cleared with `xattr` instead.

**Considered Options**: GoReleaser Pro split and merge or its prebuilt builder (paid license); the `goreleaser-cross` image with osxcross (heavy, fragile, needs the macOS SDK); the Wails v2 cross-platform guide's action (targets v2 and is stale); Developer ID signing and notarization from day one; Windows and Linux builds (later, once daemon control works there).

**Status**: not released yet. The `gui` job in `release.yml` is disabled with `if: false`, so releases carry only the CLI.
