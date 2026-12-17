# The desktop app is a nested Go module in this repo

The desktop app lives in `gui/` with its own `go.mod`, which uses a `replace` to point at the root module. It shares the repo, and the release tag, with the CLI. The app talks to the daemon through `internal/server`, whose API has no version, so one commit and one tag keep the two compatible. Because the app sits under the root module path, Go lets it import `internal/server`. The root `go.mod` never sees Wails or CGO, so library users and the `CGO_ENABLED=0` CLI build (ADR-0020) are unaffected, and the root `./...` skips `gui/`.

**Considered Options**: a separate repo. It could not import `internal/server`, so the client would first have to move to `pkg/` and become a public API.

**Consequences**: `gui/` needs its own CI (tests, lint, a bindings check) and its own release job. A fix that only touches the app still ships with a CLI release.
