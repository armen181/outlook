package mcp

import (
	"context"
	"fmt"
	"time"
)

// ---- data the tools expose ----

// AccountInfo describes a configured account, without credentials.
type AccountInfo struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Protocol string `json:"protocol"`
	Default  bool   `json:"default,omitempty"`
}

// FolderInfo describes a mail folder.
type FolderInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Unread int    `json:"unreadCount"`
	Total  int    `json:"totalCount"`
}

// MessageInfo describes a message; the bodies are only set when one message is read.
type MessageInfo struct {
	ID             string           `json:"id"`
	From           string           `json:"from"`
	FromName       string           `json:"fromName,omitempty"`
	To             string           `json:"to,omitempty"`
	Cc             string           `json:"cc,omitempty"`
	Subject        string           `json:"subject"`
	Date           string           `json:"date"`
	Read           bool             `json:"read"`
	HasAttachments bool             `json:"hasAttachments,omitempty"`
	Preview        string           `json:"preview,omitempty"`
	BodyText       string           `json:"bodyText,omitempty"`
	BodyHTML       string           `json:"bodyHTML,omitempty"`
	WebLink        string           `json:"webLink,omitempty"`
	Attachments    []AttachmentInfo `json:"attachments,omitempty"`
}

// AttachmentInfo describes an attachment without its content.
type AttachmentInfo struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType,omitempty"`
	Size        int64  `json:"size,omitempty"`
}

// MessagePage is one page of a listing; Next is the cursor of the following page.
type MessagePage struct {
	Messages []MessageInfo `json:"messages"`
	Next     string        `json:"next,omitempty"`
	Folder   string        `json:"folder"`
	Cached   bool          `json:"cached,omitempty"`
}

// EventInfo describes a calendar event.
type EventInfo struct {
	ID         string   `json:"id"`
	Subject    string   `json:"subject"`
	Start      string   `json:"start"`
	End        string   `json:"end"`
	AllDay     bool     `json:"allDay,omitempty"`
	Location   string   `json:"location,omitempty"`
	Organizer  string   `json:"organizer,omitempty"`
	MyResponse string   `json:"myResponse,omitempty"`
	Attendees  []string `json:"attendees,omitempty"`
	JoinURL    string   `json:"joinUrl,omitempty"`
	Preview    string   `json:"preview,omitempty"`
}

// SendRequest describes a message to send.
type SendRequest struct {
	Account    string   `json:"account"`
	To         []string `json:"to"`
	Cc         []string `json:"cc,omitempty"`
	Subject    string   `json:"subject"`
	Body       string   `json:"body"`
	BodyIsHTML bool     `json:"bodyIsHTML,omitempty"`
}

// Tools is the mailbox surface the MCP tools operate on. Implemented by the
// app server (HTTP endpoint) and usable in-process for the stdio transport.
type Tools interface {
	Accounts(ctx context.Context) ([]AccountInfo, error)
	Folders(ctx context.Context, account string) ([]FolderInfo, error)
	ListMessages(ctx context.Context, account, folder, query string, unreadOnly bool, limit int, cursor string) (*MessagePage, error)
	GetMessage(ctx context.Context, account, folder, id string) (*MessageInfo, error)
	ListEvents(ctx context.Context, account string, from, to time.Time, limit int) ([]EventInfo, error)
	GetEvent(ctx context.Context, account, id string) (*EventInfo, error)

	// Write operations — only reachable when write access is enabled.
	Send(ctx context.Context, req SendRequest) error
	Reply(ctx context.Context, account, id, body string, all bool) error
	MarkRead(ctx context.Context, account, id string, read bool) error
	Move(ctx context.Context, account, id, destination string) error
}

// ---- tool catalog ----

// ---- dispatch ----

func clamp(v, def, min, max int) int {
	if v <= 0 {
		v = def
	}
	if v < min {
		v = min
	}
	if v > max {
		v = max
	}
	return v
}

// parseWhen accepts RFC3339 timestamps and plain dates.
func parseWhen(v string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized time %q (use RFC3339 or YYYY-MM-DD)", v)
}
