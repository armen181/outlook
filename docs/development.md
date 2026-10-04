# Development

## Requirements

- Go 1.26+
- GTK 3 + WebKitGTK 4.1 development headers (desktop build only)
- A C compiler (CGO is used by `internal/webview`)

## Common tasks

```bash
make build          # CLI + server
make build-desktop  # desktop app
make test           # go test ./...
make race           # tests with the race detector
make cover          # per-package coverage
make check          # gofmt + go vet + tests
make dist           # versioned tarballs in dist/
```

## Tests

The suite is organised by package, with two kinds of heavier tests worth
knowing about:

- `internal/webview` runs a **real WebKitGTK window** in a re-executed child
  process (GTK needs the main thread). It drives the actual UI over the
  `outlookgo://` scheme against a fake Microsoft Graph: mail list, HTML reader,
  calendar, infinite scroll, recipient autocomplete, account flows. A display
  is required (`xvfb-run -a` in CI).
- `internal/server` uses an in-process fake Graph fixture for handlers,
  caching, MCP and the scheme handler.

No test touches the network or your real accounts.

## Layout

See [architecture.md](architecture.md) for the package map. Notable entry
points:

- `cmd/outlookgo/` — the CLI: `main.go` (entry, dispatch, help), `flags.go`
  (shared flag plumbing), then one file per domain — `login.go`, `accounts.go`,
  `mail.go`, `read.go`, `send.go`, `manage.go`, `search.go`, `calendar.go`,
  `events.go`, `serve.go`
- `cmd/outlookgo-desktop/` — the desktop app: `main.go` (window, single
  instance), `services.go` (tray, notifications, MCP listener), `watcher.go`
  (mail polling and unread state)
- `internal/server/assets/` — the UI (HTML/CSS/JS), embedded into the binary;
  the desktop and browser builds share these files, so UI changes apply to both
- `internal/server/session.go` — security middleware (token, Host/Origin, CSP)

## Releasing

1. Update `CHANGELOG.md`.
2. `make check`.
3. `make dist VERSION=x.y.z`.
4. Tag and push; attach the tarballs to the GitHub release.

## Style

- [AGENTS.md](../AGENTS.md) holds the rules: 300 lines per Go file, one file
  per concern, names that say what the thing does.
- `gofmt` is enforced (CI fails otherwise); `go vet` must be clean.
- Prefer the standard library; new dependencies need a good reason.
- Comments explain *why*, not *what*.
