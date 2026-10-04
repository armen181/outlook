# Architecture

Outlook Go is a Go core with two front-ends and one optional server endpoint.
Everything is one process per binary; there is no daemon.

```
outlookgo            CLI + optional HTTP server (`serve`)
outlookgo-desktop    GTK window + tray + notifications
```

## The desktop app has no listening socket

The window renders an HTML/CSS/JS interface, so it needs *something* to answer
its `fetch()` calls. Instead of a local HTTP server, the app registers its own
URI scheme:

```
window  →  outlookgo://app/            (assets served from the binary)
           outlookgo://app/api/…       (API answered in-process)
```

`internal/webview` registers the scheme with WebKitGTK and forwards every
request to `server.SchemeHandler`, which runs the *same* `http.Handler` the web
mode uses and returns the response bytes asynchronously (the backend never
blocks the UI thread while talking to Microsoft). Verify with
`ss -ltnp | grep outlookgo` → nothing.

The only socket is the optional MCP endpoint, opened while AI access is enabled
and serving nothing but `/mcp` behind a bearer token.

## Transports

| Front-end | UI delivered over | API channel | Socket |
|---|---|---|---|
| `outlookgo-desktop` | `outlookgo://app/` | in-process scheme handler | none |
| `outlookgo serve` | `http://127.0.0.1:<port>/` | loopback HTTP + session token | loopback |
| `outlookgo mcp` | – | stdio JSON-RPC | none |
| MCP HTTP (desktop) | – | `http://127.0.0.1:<port>/mcp` | loopback, on demand |

## UI parity

There is one UI: the desktop window and `serve` load the same embedded assets,
so features, styling and behaviour cannot drift. `internal/webview`'s
end-to-end test drives the real window over the scheme (mail list, HTML reader,
calendar, infinite scroll, recipient autocomplete, account flows).

## Caching

`internal/server/mailcache.go` and the calendar store keep folders, message
listings, message bodies and calendar ranges on disk
(`<config>/cache/`):

- **Serve from cache for** (`mail.cacheMinutes`, default 5) — listings are
  served from disk inside this window; after it expires the stale copy is
  returned immediately while a background refresh runs (the UI shows
  “Updating…”). `0` disables caching.
- **Keep message copies** (`mail.offlineDays`, default 30) — opened messages
  stay readable offline.
- Searches always go live; actions invalidate the affected caches; files
  untouched for 120 days are pruned at startup.

## Packages

```
internal/auth      OAuth flows (device code, PKCE, app redirect), token store
internal/graph     Microsoft Graph client + legacy Outlook REST v2 client
internal/imapmail  IMAP/SMTP client with OAuth or password auth
internal/server    HTTP API, in-process handlers, scheme handler, MCP endpoint,
                   caching, security middleware, embedded UI (assets/)
internal/notify    org.freedesktop.Notifications over D-Bus + sound
internal/tray      StatusNotifierItem tray icon over D-Bus
internal/webview   GTK3/WebKitGTK window with the outlookgo:// scheme handler
internal/mcp       Model Context Protocol server core (JSON-RPC, tools, stdio)
cmd/outlookgo-desktop  desktop shell: window, tray, watcher, single instance
```

## Background work

- Mail watcher (`cmd/outlookgo-desktop/watcher.go`): polls unread mail on the
  configured interval using the in-process handler (no HTTP self-calls) and
  raises notifications with sound; calendar reminders use
  `notifications.calendarMinutes`.
- Calendar sync: the server syncs every 5 minutes (configurable) into the
  cache, so opening the calendar never waits on the network.
- The UI refreshes on its own timer (`mail.refreshSeconds`).
