# Troubleshooting

## Sign-in

**“Approval required” (`AADSTS65001`)** — your organization has not approved the
sign-in app. The app retries automatically with the Outlook Mobile identity,
which most tenants already trust; you can also pick it explicitly
(*Settings → Sign-in → Default sign-in app → Outlook Mobile app*, or
`--client-id outlook`). If your admin must approve instead, the dialog prints a
consent link.

**`AADSTS65002`** — the chosen app identity is not preauthorized for Microsoft
Graph (Microsoft's own apps may only call the resource they were registered
for). Use the Graph CLI identity for Graph, or let the app use the Outlook
resource for first-party identities.

**`AADSTS50011` (redirect URI mismatch)** — that identity has no loopback
redirect registered. The app switches to the device code flow automatically;
the CLI prints the code and opens the sign-in page.

**Nothing happens when I click sign in** — the device-code dialog shows a code
and opens `login.microsoft.com/device` in your browser; complete the sign-in
there. The dialog closes itself when the app receives the token.

**“Back to mailbox” is missing** — it appears only when you already have an
account (adding a second one). On a first run there is nothing to go back to.

## Mail and calendar

**Pictures are missing in a message** — pictures from the internet are not
loaded by default. Use *Show pictures* in the message, or *Settings → Mail →
Load pictures from the internet*.

**Creating or answering events fails with “access denied”** — accounts that
were added with an earlier version may lack the calendar permission. Sign in
again (*account menu → Add account* with the same address).

**Empty calendar on first open** — the range is fetched once; afterwards it is
served from the cache instantly and refreshed in the background (watch for the
“Updating calendar…” note).

**Messages appear stale** — adjust *Settings → Mail → Serve from cache for*
(lower it, or set `0` to always fetch). The refresh button bypasses the cache.

**Where are saved attachments?** — the desktop app saves them to your downloads
folder and offers to open it. With `outlookgo serve` they are regular browser
downloads.

## Desktop app

**The window does not appear** — another instance may be starting; the app is
single-instance and the tray icon is the way back in. Check
`~/.local/share/applications/outlookgo.desktop` was installed with
`--install`.

**No tray icon** — some desktops need a StatusNotifierItem host (KDE, GNOME
with an extension, Waybar, …). Start with `--no-tray` if it misbehaves.

**Scrolling is not smooth** — switch on *Settings → Desktop app → Hardware
acceleration* and restart the app.

**The window needs a moment to appear after a long time in the tray** — its page
was unloaded to free memory. Switch off *Settings → Desktop app → Free memory
while hidden* to keep it.

**Reset the app** — quit it and remove `~/.config/outlookgo/` (this deletes
accounts, tokens and cache).

## Diagnostics

- Desktop log: run from a terminal (`./outlookgo-desktop`) and read stderr.
- Listener check: `ss -ltnp | grep outlookgo` (empty expected unless AI access
  is on).
- Report issues with the `outlookgo version` output and the exact provider
  error text.
