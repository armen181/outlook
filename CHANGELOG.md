# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); this project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.0] — 2026-12-24

### Less memory and CPU
- The page is unloaded five minutes after the window was hidden and comes back
  to the same view; started minimized, it is not loaded at all
  (*Settings → Desktop app → Free memory while hidden*, `desktop.freeMemory`).
- The window is drawn without the graphics card by default, which takes less
  memory (*Hardware acceleration*, `desktop.hardwareAcceleration`).
- Listings no longer download the full text of every message and event, startup
  loads the message list once, and nothing polls while the window is hidden
  except the check for new mail.

### Added
- Releases on GitHub with files for Linux, Windows and macOS, built when a
  version tag is pushed. `make dist` builds the same files locally.
- Selecting several messages: click the sender's picture, Shift+click for a
  range, Space or Ctrl+A; then mark, move, archive or delete them together.
- Complete keyboard control; `?` shows all shortcuts. They also work on layouts
  without Latin letters, and Esc closes a message after its text was clicked.
- Previous/next buttons in an open message, a folder filter in the move dialog,
  undo-safe actions: a failed action puts the messages back and offers a retry.
- Pictures embedded in messages are shown. Pictures from the internet can be
  loaded for a single message; text copied into a new message leaves them out.
- The desktop app saves attachments to the downloads folder.
- Mail you sent shows its recipients instead of your own name.
- IMAP folders for sent mail, drafts, trash, junk and archive are recognised:
  they come first, have their icons and can be used by the actions.
- Replies and forwards keep the original message with its formatting, and
  forwards its attachments. Attachments may have up to 25 MB in total.
- Messages can go to Cc or Bcc recipients only.
- Settings: mark as read when opened (`mail.markReadOnOpen`), first day of the
  week (`calendar.weekStart`), port for AI access (`mcp.port`, default 8485).

### Changed
- All-day events: `end` is the last day of the event, in the API and with
  `outlookgo event-new --all-day`.
- MCP: list results are objects in `structuredContent`, the version is
  negotiated as the specification asks, and message text is readable plain text.
- Editing an event sends only the fields that were changed.
- The week view uses the whole window; short meetings show their title.
- New sign-ins ask for permission to change the calendar. Accounts added earlier
  have to sign in again before they can create or answer events.
- The format of the offline cache changed; old files are removed at startup.

### Fixed
- Deleting on IMAP accounts without a (reachable) trash folder removed the
  message for good. It is refused now, unless deleting permanently was asked for
  and confirmed (`outlookgo delete --permanent`).
- SMTP on port 587 (iCloud and Outlook presets) could not send.
- An expired sign-in is no longer shown as a missing connection.
- Links in messages open in the browser whatever target their sender chose.
- Text sent by IMAP accounts: the plain-text part lost its line breaks, and
  pictures inside the text arrived as attachments without a name.
- Calendar invitations and text files sent inline to IMAP accounts were mixed
  into the message text. They are listed as attachments.
- MCP: `get_message` reports whether an IMAP message was read, and its text when
  the sender only provided HTML.
- Bcc recipients were visible to the other recipients of IMAP accounts' mail.
- `outlookgo events` showed times in UTC instead of local time.
- All-day events moved to another day in some time zones.
- Removing all attendees of an event had no effect.
- `outlookgo list --unread` was ignored for IMAP accounts.
- `outlookgo logout` left the account's mail in the offline cache.
- Refreshing the calendar did not update a month further away.
- The search field was missing in narrow windows.
- `scripts/install.sh` failed when started from a release archive, and its menu
  entry had no icon.
- Settings and tokens are written in one step: a crash can no longer leave half
  a file behind.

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
