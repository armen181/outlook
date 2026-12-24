# Security

## Data at rest

- OAuth tokens and IMAP secrets live in `~/.config/outlookgo/tokens/` with
  `0600` permissions (directory `0700`).
- The configuration (`config.json`) is `0600`; it never contains passwords,
  and the MCP token can be rotated from the UI.
- The cache (`~/.config/outlookgo/cache/`) holds mail listings and message
  bodies for offline use; prune it by lowering *Keep message copies* or
  deleting the directory. Signing out deletes the account's part of it, in the
  app and with `outlookgo logout`.

## Network

| Surface | Protection |
|---|---|
| Desktop app | **no listening socket** (UI served over `outlookgo://`, API answered in-process) |
| `outlookgo serve` | binds `127.0.0.1` by default; per-process session token on every API call; Host guard (DNS rebinding) and Origin guard (CSRF); non-loopback binds require an explicit opt-in |
| MCP endpoint | loopback only, bearer token, read-only unless enabled, per-call audit log |

TLS is used for all provider connections (Graph, IMAP/SMTP, token endpoints).
SMTP on port 587 starts unencrypted by design and must switch to TLS before the
password is sent; without TLS nothing is sent.

## Rendering

- Mail HTML is rendered inside a **sandboxed iframe** (no scripts, no
  same-origin), served from a `blob:` URL, with a restrictive inner CSP.
- **Remote images are blocked by default** (`mail.loadRemoteImages` opts in),
  because they tell the sender when a message was read. *Show pictures* loads
  them for one message. Pictures that came with the message are shown (up to
  2 MB each, 8 MB together; larger ones are listed as attachments).
- The UI enforces a strict CSP (`default-src 'self'`, no inline scripts from
  the network), `X-Frame-Options: DENY`, `nosniff` and `no-referrer`.

## Credentials and identities

- Default sign-in uses the *Microsoft Graph Command Line Tools* public client;
  you can point at your own app registration (`--client-id`, or *Settings →
  Sign-in*), or use the Outlook Mobile identity for tenants that restrict
  third-party apps.
- Consent is granted per app identity. If your tenant requires admin approval
  you will see `AADSTS65001`; the app suggests the exact fix (see
  [troubleshooting](troubleshooting.md)).

## Reporting

Please open an issue for security-relevant bugs, or contact the maintainer
privately for anything exploitable.
