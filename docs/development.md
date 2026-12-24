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
make dist           # release archives for all systems in dist/
```

## Tests

The suite is organised by package, with two kinds of heavier tests worth
knowing about:

- `internal/webview` runs a **real WebKitGTK window** in a re-executed child
  process (GTK needs the main thread). It drives the actual UI over the
  `outlookgo://` scheme against a fake Microsoft Graph. `testdata/ui.js` holds
  the page scenarios (selection, shortcuts, drafts, dates, errors …) and
  `testdata/context.js` those with several accounts, slow answers and things
  that happen at the same time; add one for every change of the page. A display
  is required (the release workflow uses `xvfb-run -a`). The window stays hidden
  unless `OG_TEST_SHOW=1` is set.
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
- `cmd/outlookgo-desktop/` — the desktop app: `main.go` (start), `instance.go`
  (single instance), `window.go` (page and visibility), `services.go` (tray,
  notifications, settings), `mcp.go` (MCP listener), `watcher.go` and
  `mailstate.go` (mail polling, reminders)
- `internal/server/assets/` — the UI (HTML/CSS/JS), embedded into the binary;
  the desktop and browser builds share these files, so UI changes apply to both
- `internal/server/session.go` — security middleware (token, Host/Origin, CSP)

## Releasing

GitHub builds only when a version tag is pushed
(`.github/workflows/release.yml`). Branches and pull requests start nothing, so
run `make check` before pushing them.

1. In `CHANGELOG.md`, rename *Unreleased* to the new version with its date and
   start a new empty *Unreleased* section.
2. `make check`, commit and push.
3. `git tag v1.2.3 && git push origin v1.2.3`.

The workflow then runs the tests, builds the archives (`scripts/package.sh`),
starts the program once on Linux, Windows and macOS, and publishes the GitHub
release with the archives, `checksums.txt` and the text from the changelog
(`scripts/release-notes.sh`). If a step fails, nothing is published. A tag with
a suffix such as `v1.2.3-rc.1` becomes a pre-release.

`make dist VERSION=1.2.3` builds the same archives locally; it needs Linux on
amd64 with the packages of the desktop build and `zip`.

## Style

- [AGENTS.md](../AGENTS.md) holds the rules: 300 lines per Go file, one file
  per concern, names that say what the thing does.
- `gofmt` is enforced (a release fails otherwise); `go vet` must be clean.
- Prefer the standard library; new dependencies need a good reason.
- Comments explain *why*, not *what*.
