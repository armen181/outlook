package server

import (
	"context"
	"fmt"
	"outlookgo/internal/graph"
	"outlookgo/internal/mcp"
	"strings"
)

func (t *mcpTools) Send(ctx context.Context, req mcp.SendRequest) error {
	acct, err := t.account(req.Account)
	if err != nil {
		return err
	}
	if !isGraph(acct) {
		return fmt.Errorf("sending through AI access requires a Microsoft 365 / Outlook.com account")
	}
	bodyType := "text"
	if req.BodyIsHTML {
		bodyType = "html"
	}
	msg := graph.DraftMessage{
		Subject: req.Subject,
		Body:    &graph.ItemBody{ContentType: bodyType, Content: req.Body},
	}
	for _, addr := range req.To {
		if strings.TrimSpace(addr) != "" {
			msg.ToRecipients = append(msg.ToRecipients, graph.Recipient{EmailAddress: graph.EmailAddress{Address: strings.TrimSpace(addr)}})
		}
	}
	for _, addr := range req.Cc {
		if strings.TrimSpace(addr) != "" {
			msg.CcRecipients = append(msg.CcRecipients, graph.Recipient{EmailAddress: graph.EmailAddress{Address: strings.TrimSpace(addr)}})
		}
	}
	if err := graph.NewClient(*acct).SendMessage(ctx, msg, true); err != nil {
		return err
	}
	t.s.invalidateMessageLists(acct.Key())
	return nil
}

func (t *mcpTools) Reply(ctx context.Context, account, id, body string, all bool) error {
	acct, err := t.account(account)
	if err != nil {
		return err
	}
	if !isGraph(acct) {
		return fmt.Errorf("replying through AI access requires a Microsoft 365 / Outlook.com account")
	}
	if err := graph.NewClient(*acct).Reply(ctx, id, body, all); err != nil {
		return err
	}
	t.s.invalidateMessageLists(acct.Key())
	return nil
}

func (t *mcpTools) MarkRead(ctx context.Context, account, id string, read bool) error {
	acct, err := t.account(account)
	if err != nil {
		return err
	}
	if !isGraph(acct) {
		return fmt.Errorf("this operation requires a Microsoft 365 / Outlook.com account")
	}
	action := "unread"
	if read {
		action = "read"
	}
	if err := graphAction(ctx, graph.NewClient(*acct), id, action, ""); err != nil {
		return err
	}
	t.s.invalidateMailCaches(acct.Key(), []string{id})
	return nil
}

func (t *mcpTools) Move(ctx context.Context, account, id, destination string) error {
	acct, err := t.account(account)
	if err != nil {
		return err
	}
	if !isGraph(acct) {
		return fmt.Errorf("this operation requires a Microsoft 365 / Outlook.com account")
	}
	if strings.TrimSpace(destination) == "" {
		return fmt.Errorf("destination is required")
	}
	if _, err := graph.NewClient(*acct).MoveMessage(ctx, id, destination); err != nil {
		return err
	}
	t.s.invalidateMailCaches(acct.Key(), []string{id})
	return nil
}
