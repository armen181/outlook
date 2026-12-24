package mcp

type toolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	write       bool           // requires write access
}

func obj(props map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func num(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }

func boolp(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }

func catalog() []toolSpec {
	return []toolSpec{
		{
			Name:        "list_accounts",
			Description: "List the mail accounts configured in Outlook Go (addresses only, never credentials).",
			InputSchema: obj(map[string]any{}),
		},
		{
			Name:        "list_folders",
			Description: "List mail folders with unread and total counts for an account.",
			InputSchema: obj(map[string]any{"account": str("Account email; defaults to the default account.")}),
		},
		{
			Name: "list_messages",
			Description: "List or search messages in a folder, newest first. Use `query` for a mailbox search, " +
				"`cursor` (from a previous call) to fetch the next page.",
			InputSchema: obj(map[string]any{
				"account":     str("Account email; defaults to the default account."),
				"folder":      str("Folder id or well-known name (inbox, sentitems, drafts, deleteditems, archive). Default: inbox."),
				"query":       str("Free-text search across the mailbox (ignores folder)."),
				"unread_only": boolp("Only return unread messages."),
				"limit":       num("Maximum messages to return (1-100, default 25)."),
				"cursor":      str("Opaque cursor from the previous page."),
			}),
		},
		{
			Name:        "get_message",
			Description: "Fetch one message with its body text (and HTML) and attachment list.",
			InputSchema: obj(map[string]any{
				"account": str("Account email; defaults to the default account."),
				"folder":  str("Folder the message is in; only needed for IMAP accounts (default: inbox)."),
				"id":      str("Message id from list_messages."),
			}, "id"),
		},
		{
			Name:        "list_events",
			Description: "List calendar events overlapping a time window (defaults to the next 7 days).",
			InputSchema: obj(map[string]any{
				"account": str("Account email; defaults to the default account."),
				"from":    str("Window start, RFC3339 or YYYY-MM-DD (default: now)."),
				"to":      str("Window end (default: from + 7 days)."),
				"limit":   num("Maximum events (1-250, default 100)."),
			}),
		},
		{
			Name:        "get_event",
			Description: "Fetch one calendar event, including attendees and the online-meeting link.",
			InputSchema: obj(map[string]any{
				"account": str("Account email; defaults to the default account."),
				"id":      str("Event id from list_events."),
			}, "id"),
		},
		{
			Name:        "send_email",
			Description: "Send a new email (requires write access to be enabled in Outlook Go).",
			InputSchema: obj(map[string]any{
				"account": str("Account email; defaults to the default account."),
				"to":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Recipient addresses."},
				"cc":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Carbon-copy addresses."},
				"subject": str("Subject line."),
				"body":    str("Message body."),
				"html":    boolp("Treat the body as HTML."),
			}, "to", "subject", "body"),
			write: true,
		},
		{
			Name:        "reply_message",
			Description: "Reply to a message (requires write access).",
			InputSchema: obj(map[string]any{
				"account": str("Account email; defaults to the default account."),
				"id":      str("Message id being replied to."),
				"body":    str("Reply text."),
				"all":     boolp("Reply to all recipients."),
			}, "id", "body"),
			write: true,
		},
		{
			Name:        "mark_read",
			Description: "Mark a message read or unread (requires write access).",
			InputSchema: obj(map[string]any{
				"account": str("Account email; defaults to the default account."),
				"id":      str("Message id."),
				"read":    boolp("true to mark read, false for unread."),
			}, "id"),
			write: true,
		},
		{
			Name:        "move_message",
			Description: "Move a message to another folder (requires write access).",
			InputSchema: obj(map[string]any{
				"account":     str("Account email; defaults to the default account."),
				"id":          str("Message id."),
				"destination": str("Destination folder id or well-known name (archive, deleteditems, inbox, …)."),
			}, "id", "destination"),
			write: true,
		},
	}
}

// toolCatalog is the list advertised to clients (write tools only when allowed).
func (s *Server) toolCatalog() []map[string]any {
	out := make([]map[string]any, 0, len(catalog()))
	for _, t := range catalog() {
		if t.write && !s.AllowWrite {
			continue
		}
		out = append(out, map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"inputSchema": t.InputSchema,
			"annotations": map[string]any{
				"readOnlyHint":    !t.write,
				"destructiveHint": t.write,
			},
		})
	}
	return out
}
