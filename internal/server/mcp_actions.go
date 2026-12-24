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
	c := composed{To: req.To, Cc: req.Cc, Subject: req.Subject, Body: req.Body, HTML: req.BodyIsHTML}
	msg, err := c.graphDraft()
	if err != nil {
		return err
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
	t.s.afterAction(acct, "", []string{id}, action)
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
	t.s.afterAction(acct, "", []string{id}, "move")
	return nil
}
