# AI access (MCP)

Outlook Go can act as a **Model Context Protocol** server so local AI agents
(Claude Desktop, Cursor, and other MCP clients) can read your mail and calendar
while assisting you.

## Protocol

The HTTP endpoint implements the **2026-07-28** revision — stateless
Streamable HTTP: one JSON-RPC message per POST, `MCP-Protocol-Version`,
`Mcp-Method` and `Mcp-Name` headers validated against the body (mismatch →
`400` with error `-32020`) — and still answers older clients that open with the
`initialize` handshake (2025-11-25, 2025-06-18 and 2025-03-26; an unknown
version is answered with the newest one). `outlookgo mcp` speaks the same protocol over stdio.

## Enabling it

*Settings → AI access (MCP)* → **Let AI agents read this mailbox**. Enabling
mints a 256-bit access token; the panel shows the endpoint and ready-to-paste
configurations for both transports.

```json
// Streamable HTTP — the app must be running
{"mcpServers": {"outlookgo": {"type": "http", "url": "http://127.0.0.1:8485/mcp",
                              "headers": {"Authorization": "Bearer <token>"}}}}
```

```json
// stdio — the agent launches the CLI (same config and tokens, app not needed)
{"mcpServers": {"outlookgo": {"command": "outlookgo", "args": ["mcp"]}}}
```

The desktop app listens on port 8485 (`mcp.port`, *Settings → AI access → Port*),
so the address in your agent's configuration stays valid after a restart. If the
port is taken, another one is used and shown in the panel. `outlookgo serve`
answers on its own address instead.

`outlookgo mcp` refuses to start while AI access is off unless you pass
`--force` (add `--allow-write` to expose the write tools for that session).

## Tools

Read-only (always available):

| Tool | Purpose |
|---|---|
| `list_accounts` | accounts configured (addresses only, never credentials) |
| `list_folders` | folders with unread/total counts |
| `list_messages` | list/search a folder, with cursor paging |
| `get_message` | one message with body text/HTML and attachments |
| `list_events` | events in a time window |
| `get_event` | one event with attendees and the join link |

Only when *Allow changes* is enabled:

| Tool | Purpose |
|---|---|
| `send_email` | send a new message |
| `reply_message` | reply (or reply-all) |
| `mark_read` | mark read/unread |
| `move_message` | move to another folder |

Results are returned as text and as `structuredContent`, which is always an
object: `list_messages` returns `{"messages": […], "next": …}` (pass `next` as
`cursor` for the next page), other lists `{"result": […]}`. Pictures inside a
message are not part of the result, only listed as attachments. The body text of HTML
mail is readable plain text without styles, scripts or entities.

## Security model

- **Off by default** — nothing is exposed until you enable it.
- **Loopback only** — the endpoint binds `127.0.0.1` and inherits the
  host/DNS-rebinding guard.
- **Bearer token required** — rotate it any time; agents using the old token
  lose access immediately.
- **Cross-origin requests are refused** (403) so a web page cannot drive the
  endpoint through your browser.
- **Read-only by default** — write tools appear only with *Allow changes*.
- **Audit trail** — every tool call is logged with the peer address.
- Practical scope: results come from the local cache when it is fresh, so they
  may lag by the cache window (`mail.cacheMinutes`).
