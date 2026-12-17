# The desktop app uses Wails v3 with a plain JavaScript frontend

The app is built on Wails v3, which renders with the system webview (WKWebView on macOS), so the binary stays small and UI polish is plain HTML and CSS. The frontend is plain JavaScript with no bundler, framework or Node build. Go calls go through Wails-generated bindings (`make gui-bindings`), and CI fails when the committed bindings are stale, so renaming a Go method breaks the build instead of a button. Go pushes updates to the frontend as events. The bindings handle requests from the frontend.

**Considered Options**: Fyne (pure Go with no JS, but self-drawn widgets would make the custom cards and styling the app needed costly; reconsidered after the first version and rejected); Electron (much larger); a Vite plus Svelte or React frontend (Wails' default templates; deferred until the UI is big enough to need it); calling services by name with `Call.ByName` (the first version; replaced because renames failed silently).

**Consequences**: Wails needs CGO, so the app cannot be cross-compiled like the CLI (ADR-0028). Events stay untyped, because typed events need `init()` functions, which the `gochecknoinits` lint rule forbids.
