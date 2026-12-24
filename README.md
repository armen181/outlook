# Outlook Go

**A native Linux desktop client for Outlook / Microsoft 365 and IMAP** — mail,
calendar, system tray, notifications and an optional MCP endpoint for AI
agents. Written in Go: one binary, no Electron, no runtime dependencies beyond
GTK/WebKitGTK.

![Mail](docs/screenshots/mail.png)

## Features

**Mail**
- Folder chips with unread counts (Inbox-first), newest-first list with avatars,
  unread markers, attachment icons and preview text
- Reading pane with **rendered HTML** (sandboxed), embedded pictures,
  attachments with save, open-in-Outlook link, mark-read-on-open (optional)
- Pictures from the internet stay blocked until you ask for them
- Reply / reply-all / forward, move, archive, delete (with confirmation),
  search, infinite scroll
- Select several messages: click the picture of the sender, Shift+click for a
  range, or press Space, then move, archive, delete or mark them together
- **Recipient autocomplete** built from your own mailbox (no extra permissions)
- Compose with a rich editor (formatting, links, inline images, HTML source),
  attachments, signature, Cc/Bcc and draft autosave

**Calendar**
- Month and Week views, day agenda, event details with attendees and their
  responses, join-online-meeting and open-in-Outlook links
- Create / edit / delete events, accept / tentative / decline invitations
- Background sync with a local cache: opening the calendar is instant

**Shell**
- System tray (open, sync now, settings, quit), desktop notifications with
  sound, close-to-tray by default, XDG desktop entry (`--install`)
- Light/dark themes and complete keyboard control — press `?` for the list
- Light on resources: the page is unloaded while the app sits in the tray

**Accounts & AI**
- Microsoft 365 / Outlook.com (OAuth device code or browser), IMAP/SMTP with
  password or app password, Gmail/iCloud/Yahoo/QQ/163 presets
- Multi-account with a default account picker; per-account sign-out
- Offline-friendly disk cache for folders, listings and message bodies
- Optional **MCP server** so local AI agents can read (and, if you allow it,
  act on) your mailbox — off by default, token-protected (see
  [docs/mcp.md](docs/mcp.md))

## Screenshots

| | |
|---|---|
| ![Reader](docs/screenshots/reader.png) | ![Calendar](docs/screenshots/calendar.png) |
| ![Compose](docs/screenshots/compose.png) | ![Recipient suggestions](docs/screenshots/compose-suggest.png) |

## Install

Every release on GitHub has ready-made files:

| System | File name ends with | Contents |
|---|---|---|
| Linux | `linux-amd64.tar.gz` | desktop app, web app, command line |
| Linux on ARM | `linux-arm64.tar.gz` | web app, command line |
| Windows | `windows-amd64.zip`, `windows-arm64.zip` | web app, command line |
| macOS | `macos-arm64.tar.gz` (Apple chip), `macos-amd64.tar.gz` (Intel) | web app, command line |

On Linux unpack the archive and run `./install.sh`. On Windows and macOS open a
terminal in the unpacked folder and run `outlookgo serve` (`.\outlookgo serve`,
`./outlookgo serve`): the app opens in your browser. The desktop window with
tray icon and notifications exists for Linux only.

The Windows and macOS programs are not signed. macOS refuses to start them until
`xattr -d com.apple.quarantine outlookgo` was run in the unpacked folder.

### From source

Requires Go 1.26+; the desktop build needs GTK 3 and WebKitGTK 4.1 dev packages.

```bash
# Debian/Ubuntu
sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev build-essential pkg-config
# Fedora
sudo dnf install gtk3-devel webkit2gtk4.1-devel gcc pkgconf
# Arch
sudo pacman -S gtk3 webkit2gtk-4.1 base-devel pkgconf

git clone https://github.com/<you>/outlookgo && cd outlookgo
./scripts/install.sh
```

`scripts/install.sh` builds both binaries and installs them into `~/.local/bin`
plus the application-menu entry. It takes `--system` (install into
`/usr/local`, needs root), `--prefix DIR`, `--no-desktop` (CLI/server only) and
`--uninstall`. Without the GTK/WebKitGTK development packages it skips the
desktop app and installs the CLI.

Prefer to do it by hand:

```bash
make build            # CLI + server (pure Go)
make build-desktop    # desktop app (CGO: GTK + WebKitGTK)
make install-desktop  # adds "Outlook Go" to the application menu
make check            # gofmt, go vet, tests
```

Binaries land in `./outlookgo` and `./outlookgo-desktop`; `make dist` writes
the release archives for all systems into `dist/`.

## Quick start

```bash
./outlookgo-desktop                    # desktop app (recommended)
./outlookgo login you@company.com      # CLI sign-in (device code)
./outlookgo list --folder inbox        # list mail
./outlookgo serve                      # same UI in a browser (opt-in)
```

Sign in from the app: **account menu → Add account → Sign in**. A code is shown
and the Microsoft page opens in your browser; the app completes the login by
itself. For IMAP accounts use *Add account → IMAP account…*.

## How it works

The desktop window renders the same UI as `outlookgo serve`, loaded from the
binary over the app's own URI scheme (`outlookgo://app/`). The page's
`fetch("/api/…")` calls are answered by the Go backend **in-process**, so the
app opens **no listening socket** — verify with `ss -ltnp | grep outlookgo`.
The only exception is the optional MCP endpoint, which binds loopback while AI
access is enabled. Details: [docs/architecture.md](docs/architecture.md).

Security model in short: loopback-only binding where a socket exists, a
per-process session token, Host/Origin guards (DNS rebinding and CSRF), strict
CSP, mail HTML rendered in a sandboxed frame, remote images off by default,
OAuth tokens stored `0600`. Full notes: [docs/security.md](docs/security.md).

## CLI

```
outlookgo login <email> [--protocol graph|imap] [--auth oauth|password]
                        [--flow device|pkce] [--tenant T] [--client-id ID]
                        [--cloud public|us|cn|de|https://custom-authority]
                        [--provider gmail|icloud|yahoo|outlook|qq|163|126]
                        [--imap-host H] [--imap-port P] [--imap-starttls]
                        [--smtp-host H] [--smtp-port P] [--smtp-implicit-tls]
outlookgo accounts | logout <email> | default <email> | me

outlookgo folders [account]
outlookgo list    [account] [--folder inbox] [--top 25] [--unread] [--search query]
outlookgo read    [account] <id|uid> [--folder inbox] [--html]
outlookgo search  [account] <query> [--top 25] [--folder inbox]
outlookgo attachments [account] <id|uid> [--save dir]

outlookgo send    [account] --to a@b[,c@d] [--cc ...] [--bcc ...] --subject S
                            (--body B | --body-file f | --body -) [--html] [--attach f1,f2]
outlookgo reply   [account] <id|uid> [--all] (--body B | --body-file f)
outlookgo forward [account] <id|uid> --to a@b [--body B]

outlookgo move    [account] <id|uid> <destination>
outlookgo delete  [account] <id|uid> [--permanent]
outlookgo mark    [account] <id|uid> [--unread]

outlookgo calendars | events [--from date] [--to date] [--top 100]
outlookgo event-new --subject S --start "2026-02-01 14:00" [--end ...]
                    [--all-day] [--location L] [--body B] [--attendees a@b,c@d]
                    # with --all-day, --end is the last day of the event
outlookgo event-update <id> [--subject ...] [--start ...] [--end ...]
outlookgo event-rm <id> | event-respond <id> --accept|--decline|--tentative

outlookgo serve [--addr 127.0.0.1:8484] [--no-browser]
outlookgo mcp   [--force] [--allow-write]     # MCP over stdio (AI agents)
```

`--json` produces machine-readable output. Graph well-known folders: `inbox`,
`drafts`, `sentitems`, `deleteditems`, `junkemail`, `archive` (IMAP uses the
real mailbox names).

## Documentation

- [Architecture](docs/architecture.md) — transports, caching, UI parity, layout
- [AI access (MCP)](docs/mcp.md) — tools, security model, connecting agents
- [Security](docs/security.md) — threat model and hardening
- [Troubleshooting](docs/troubleshooting.md) — approval walls, AADSTS errors, sign-in
- [Development](docs/development.md) — tests, releases, project layout

## Status

Working against Microsoft 365 (Graph) and IMAP/SMTP accounts; validated live
against a corporate M365 tenant (mail, calendar, MCP, tray, notifications).
Pre-1.0: settings formats may still change between releases.

## License

MIT — see [LICENSE](LICENSE).
