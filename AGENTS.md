# AGENTS.md — outlookgo rules for coding agents

Scope: the `outlookgo` repository (Go module `outlookgo`) on every branch.
These rules apply to new code and to code being cleaned up.

Style sources, in order of authority: this file, then
[Effective Go](https://go.dev/doc/effective_go),
[Go Code Review Comments](https://go.dev/wiki/CodeReviewComments),
[Google Go Style Guide](https://google.github.io/styleguide/go/),
[Go Doc Comments](https://go.dev/doc/comment). The rules mirror the
`eventplane` AGENTS.md so both repositories read the same way.

## 1. Guiding principles

1. Clarity — a reader can see what the code does without asking.
2. Simplicity — the simplest thing that works; no speculative abstraction.
3. Concision — high signal, no noise, no dead code.
4. Maintainability — tests protect behavior, changes stay reviewable.
5. Consistency — follow the closest existing style in the same package.

## 2. Hard rules

### 2.1 File size: at most 300 lines per `.go` file

Production and test files alike. Split by responsibility, not by line number:

- One file = one concern. Examples in this repo: `internal/graph/client.go`,
  `internal/graph/messages.go`, `internal/graph/calendar.go`;
  `internal/server/api_mail.go` + `api_send.go` + `api_action.go`; the CLI in
  `cmd/outlookgo/` is split by domain (`mail.go`, `login.go`, `calendar.go`).
- Move a coherent method set together with its private helpers and types.
- Tests: one `_test.go` per scenario group, named after the scenario
  (`mailactions_test.go`, `cache_body_test.go`), shared fixtures in
  `helpers_test.go` / `fixture_test.go`.
- Never move code across packages to satisfy the limit; split the package's
  files first.
- Splits are refactors: exported symbols and behavior stay unchanged.

The GTK/WebKitGTK window keeps its C helpers in `native_linux.c` with
declarations in `native_linux.h`; the 300-line rule applies to the Go files.

### 2.2 Gates (must pass before "done")

```sh
gofmt -l .                 # must print nothing
go build ./...
go vet ./...
go test -timeout 300s ./...   # or: make check
make lint                  # golangci-lint (.golangci.yml)
```

Tests that need a display run headless with
`xvfb-run -a go test ./internal/webview/`. A change is not done until the
full suite passes; report exactly what ran.

### 2.3 Naming

- Packages: lowercase, one word, no stutter.
- Functions: verb for actions, noun for results. No `Get` prefix — the
  exception is `graph.Client.GetMessage` / `GetEvent` and the MCP tool methods,
  which mirror the Graph and MCP API names on purpose.
- Industry initialisms only, correctly cased: `ID`, `URL`, `HTTP`, `TLS`,
  `JSON`, `API`, `MCP`, `IMAP`, `SMTP`, `HTML` (`accountID`, `baseURL`).
- Do not repeat the receiver or package name in a method name.
- Variables: length proportional to scope; `i` for loops, `err` for errors.
- Boolean fields read as predicates (`unread`, `stale`, `cached`).
- Test names: `TestServerCacheServesStaleCopy`, subtests as sentences.

### 2.4 Functions

- One job per function; if the name needs "and", split it.
- More than three or four parameters means an options struct with named
  fields (`graph.ListOptions`, `imapmail.Outgoing`).
- Handle errors first and return early; keep the happy path flat.
- No `init()` for wiring — wire explicitly from `main`/constructors.
- `panic` only for impossible states, never across a package boundary.

### 2.5 Errors

- Handle every error exactly once: return it (wrapped) or act on it.
- Wrap with context and `%w`: `fmt.Errorf("fetch messages: %w", err)`.
- Error strings: lowercase, no trailing punctuation, no "failed to".
- Inspect with `errors.Is` / `errors.As`, never by string matching.
- `_ =` is allowed only where the error cannot change behavior (closing a
  response body, writing to a test buffer) and deserves a comment otherwise.
- Libraries do not log or exit; the binaries log at the boundary.
- Never log tokens, message bodies or account data.

### 2.6 Context and concurrency

- `ctx context.Context` comes first; never `nil`, never stored in a struct.
- Every goroutine has an exit path tied to the context or an explicit stop.
- Channels are owned by their sender; prefer bounded queues.
- Shared state is guarded by a mutex; run `go test -race` after changing it.
- Timeouts on every network or IO call.

### 2.7 Comments and documentation

- Every package has a package comment; every exported name has a doc comment
  starting with the name and ending with a period.
- Comments explain *why*. No commented-out code, no stale docs.
- Behavior changes update the matching document in `docs/` in the same change.

### 2.8 Tests

- Table-driven with `t.Run` and descriptive case names.
- Use `t.Helper()`, `t.Cleanup()`, `t.TempDir()`.
- No `time.Sleep` for synchronization — poll with a deadline
  (`testutil.WaitFor`). The WebKitGTK window tests are the exception: they
  drive the GTK main loop and settle the engine with short waits.
- Failure output contains got, want and the input.
- A bug fix starts with a test that fails before the fix.

## 3. outlookgo-specific conventions

- Sign-in never leaves the app: the Microsoft page loads in the app window and
  returns through the `msauth://` redirect. Do not add an external-browser or
  admin-consent requirement.
- Identity is fixed by `internal/auth`: the Outlook Mobile client ID works
  without tenant consent, and it may only call the Outlook resource. Graph
  accounts keep the Graph client ID.
- The desktop app opens **no listening socket**. The UI is served over the
  `outlookgo://` scheme and answered in-process. The only socket is the
  optional, loopback-only MCP endpoint while AI access is enabled.
- Everything user-visible is configurable in settings and validated in
  `internal/config` (`Settings.Validate`); partial updates must merge with
  defaults.
- Cache writes go through `internal/server` helpers so the
  stale-while-revalidate contract (`cached`, `refreshing`, `syncedAt`) holds.
- MCP tools stay read-only unless writes are explicitly allowed; every call is
  audited and the token is generated, never hard-coded.

## 4. Workflow

- Read the surrounding code first; match its patterns before inventing new.
- Keep refactor-only commits separate from behavior changes.
- Never commit, amend, push or open PRs unless the user asks.
- Commit style: `feat(scope): …`, `fix(scope): …`, `refactor(scope): …`,
  `docs: …`, `chore(build): …` — one concern per commit.
- After changes, run the section 2.2 gates and report what passed.
