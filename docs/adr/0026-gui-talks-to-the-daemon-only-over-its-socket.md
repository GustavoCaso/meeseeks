# The desktop app talks to the daemon only over its Unix socket

The app is one more daemon client, like the CLI and TUI. It reads status, statistics and logs and sends commands through `internal/server` over the Unix socket, and it opens no network listener. Every daemon endpoint, `stop` and `run` included, is a GET with no authentication. Exposed on localhost TCP, any website the user visits could trigger them with a browser request. The app polls statistics from Go (with `logs=false`, so it does not download every program's output) and pushes a `state` event to the frontend only when something changed.

**Considered Options**: serving the UI to a browser in Wails server mode; a localhost TCP API.

**Consequences**: the daemon API stays poll-based. Anything more real-time than the poll interval would need a streaming statistics endpoint.
