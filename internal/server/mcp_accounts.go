package server

import (
	"context"
	"fmt"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/mcp"
	"strings"
	"time"
)

type mcpTools struct {
	s   *Server
	max int
}

// account resolves an optional account reference ("" = default account).
func (t *mcpTools) account(ref string) (*config.Account, error) {
	return t.s.account(strings.TrimSpace(ref))
}

func (t *mcpTools) limit(n int) int {
	if n <= 0 {
		n = 25
	}
	if t.max > 0 && n > t.max {
		n = t.max
	}
	return n
}

func (t *mcpTools) Accounts(ctx context.Context) ([]mcp.AccountInfo, error) {
	accounts := t.s.accountSnapshot()
	def := t.s.defaultAccountRef()
	out := make([]mcp.AccountInfo, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, mcp.AccountInfo{
			Name: a.Name, Email: a.Email, Protocol: a.Protocol,
			Default: a.Email == def || (def == "" && a.Email == accounts[0].Email),
		})
	}
	return out, nil
}

func (t *mcpTools) Folders(ctx context.Context, account string) ([]mcp.FolderInfo, error) {
	acct, err := t.account(account)
	if err != nil {
		return nil, err
	}
	folders, err := t.s.fetchFolders(ctx, acct)
	if err != nil {
		return nil, err
	}
	out := make([]mcp.FolderInfo, 0, len(folders))
	for _, f := range folders {
		out = append(out, mcp.FolderInfo{ID: f.ID, Name: f.Name, Unread: f.UnreadCount, Total: f.TotalCount})
	}
	return out, nil
}

func (t *mcpTools) ListMessages(
	ctx context.Context, account, folder, query string, unreadOnly bool, limit int, cursor string,
) (*mcp.MessagePage, error) {
	acct, err := t.account(account)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(folder) == "" {
		folder = "inbox"
	}
	limit = t.limit(limit)
	msgs, next, err := t.s.fetchMessages(ctx, acct, folder, strings.TrimSpace(query), limit, unreadOnly, cursor)
	if err != nil {
		return nil, err
	}
	page := &mcp.MessagePage{Folder: folder, Next: next}
	for _, m := range msgs {
		page.Messages = append(page.Messages, mcp.MessageInfo{
			ID: m.ID, From: m.From, FromName: m.FromName, To: m.To, Subject: m.Subject, Date: m.Date,
			Read: m.Read, HasAttachments: m.HasAttachments, Preview: m.Preview,
		})
	}
	return page, nil
}

func (t *mcpTools) GetMessage(ctx context.Context, account, folder, id string) (*mcp.MessageInfo, error) {
	acct, err := t.account(account)
	if err != nil {
		return nil, err
	}
	detail, err := t.s.messageDetail(ctx, acct, folder, id, false)
	if err != nil {
		return nil, err
	}
	info := &mcp.MessageInfo{
		ID: detail.ID, From: detail.From, To: detail.To, Cc: detail.Cc,
		Subject: detail.Subject, Date: detail.Date, Read: detail.Read,
		BodyText: detail.Text, BodyHTML: detail.HTML, WebLink: detail.WebLink,
	}
	for _, a := range detail.Attachments {
		info.Attachments = append(info.Attachments, mcp.AttachmentInfo{Name: a.Name, ContentType: a.ContentType, Size: a.Size})
		info.HasAttachments = true
	}
	return info, nil
}

func (t *mcpTools) ListEvents(ctx context.Context, account string, from, to time.Time, limit int) ([]mcp.EventInfo, error) {
	acct, err := t.account(account)
	if err != nil {
		return nil, err
	}
	if !isGraph(acct) {
		return nil, fmt.Errorf("the calendar is available for Microsoft 365 / Outlook.com accounts")
	}
	events, err := t.s.calendarEvents(ctx, acct, from, to)
	if err != nil {
		return nil, err
	}
	if len(events) > limit {
		events = events[:limit]
	}
	out := make([]mcp.EventInfo, 0, len(events))
	for _, e := range events {
		out = append(out, eventInfo(e))
	}
	return out, nil
}

func (t *mcpTools) GetEvent(ctx context.Context, account, id string) (*mcp.EventInfo, error) {
	acct, err := t.account(account)
	if err != nil {
		return nil, err
	}
	if !isGraph(acct) {
		return nil, fmt.Errorf("the calendar is available for Microsoft 365 / Outlook.com accounts")
	}
	ev, err := graph.NewClient(*acct).GetEvent(ctx, id)
	if err != nil {
		return nil, err
	}
	info := eventInfo(eventDTO(*ev, acct.Email))
	return &info, nil
}

func eventInfo(e calendarEventDTO) mcp.EventInfo {
	info := mcp.EventInfo{
		ID: e.ID, Subject: e.Subject, Start: e.Start, End: e.End, AllDay: e.AllDay,
		Location: e.Location, Organizer: e.Organizer, MyResponse: e.MyResponse,
		JoinURL: e.JoinURL, Preview: e.Preview,
	}
	for _, a := range e.Attendees {
		info.Attendees = append(info.Attendees, a.Address)
	}
	return info
}
