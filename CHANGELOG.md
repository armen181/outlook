# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); this project uses
[Semantic Versioning](https://semver.org/).

## [0.1.0] — 2026-10-04

First release.

### Mail
- Microsoft 365 / Outlook.com accounts through Microsoft Graph, plus IMAP/SMTP
  accounts (password or app password) with provider presets for Gmail, iCloud,
  Yahoo, QQ, 163 and 126.
- Android-style sign-in: the Microsoft page opens inside the app window and
  returns through the app's own `msauth://` redirect, so no browser switch and
  no admin consent are needed. Device-code and PKCE flows are available too.
- Folder chips with unread counts, avatar list rows, infinite scroll, search,
  multi-select, move/archive/delete, unread filter and recipient autocomplete.
- Reading pane with rendered HTML, attachments, reply/reply-all/forward.
- Rich composer: formatting toolbar (bold, italic, underline, strikethrough,
  lists, quote, code, links, inline images, HTML source), attachments by
  button, drag & drop or paste, signature, Cc/Bcc, Ctrl+Enter to send,
  unsent-draft autosave.
- Offline-friendly caching for folders, listings, message bodies and calendar
  ranges, with stale-while-revalidate so the UI opens instantly.

### Calendar
- Month and week views, day agenda, event details with attendee responses,
  create/edit/delete, accept/tentative/decline, background sync.

### Desktop
- Native GTK3 + WebKitGTK window with tray icon, desktop notifications, sound,
  close-to-tray and an XDG launcher entry (`--install`).
- The app serves its own UI over the `outlookgo://` scheme: no listening socket
  is opened unless you ask for one.
- Configurable in-app window controls, OS-dependent placement.

### Integrations
- MCP server (Streamable HTTP + stdio) so local AI agents can read the mailbox:
  read-only by default, bearer-token protected, off by default.
- CLI for scripts: accounts, folders, list, read, send, reply, forward, move,
  delete, mark, search, attachments, events, MCP and serve modes.

### Security
- Loopback-only binding by default, session token on every API call, host and
  origin checks, remote-content blocking in messages, audit log for MCP calls.
