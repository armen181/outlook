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
end-to-end tests drive the real window over the scheme (mail list, HTML reader,
calendar, composer, selection, shortcuts, account flows).

The page is plain JavaScript without a build step: `core.js` (API, dialogs,
helpers), `settings.js`, `login.js`, `mail.js`, `compose.js`, `calendar.js` and
`app.js` (views, keyboard, startup). The scripts share one scope and load in
this order. The desktop shell talks to the page only through `window.ogShell`.

## Caching

`internal/server/mailcache.go` and the calendar store keep folders, message
listings, message bodies and calendar ranges on disk
(`<config>/cache/`):

- **Serve from cache for** (`mail.cacheMinutes`, default 5) — listings are
  served from disk inside this window and fetched again after it. The calendar
  shows the old copy meanwhile (“Updating calendar…”). Without a connection, or
  with an expired sign-in, the old copy is shown with the reason. `0` disables
  caching.
- **Keep message copies** (`mail.offlineDays`, default 30) — opened messages
  stay readable offline, including the pictures embedded in them.
- Searches always go live; actions invalidate the affected caches (marking as
  read only updates the copy), and a listing requested before an action is not
  stored after it. Listings that were not refreshed for 30 days are
  pruned at startup. Signing out removes everything stored for the account.

Listings request only the fields a row shows. Message texts are transferred
when a message is opened.

## Memory and CPU

- **Hidden window** — five minutes after the window was hidden, the page and its
  web process are discarded, which frees most of the app's memory
  (`desktop.freeMemory`). Tray, notifications and AI access keep running; the
  page returns to the same view when the window is shown. It is kept while a
  dialog, a draft or a selection is open. Started minimized, the app does not
  load the page at all.
- **Hardware acceleration** is off by default (`desktop.hardwareAcceleration`,
  applied at the next start): the page consists of text and lists, and
  compositing on the graphics card costs more memory than it saves CPU.
- Rows outside the visible part of the list are neither laid out nor painted,
  refreshing changes only the rows that differ, and nothing polls while the
  window is hidden except the mail watcher.

## Packages

```
internal/auth      OAuth flows (device code, PKCE, app redirect), token store
internal/graph     Microsoft Graph client + legacy Outlook REST v2 client
internal/imapmail  IMAP/SMTP client with OAuth or password auth
internal/mailhtml  text and picture references of HTML messages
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
- Calendar sync: the server syncs every 5 minutes into the cache, so opening
  the calendar never waits on the network.
- The UI refreshes on its own timer (`mail.refreshSeconds`) while it is visible.
