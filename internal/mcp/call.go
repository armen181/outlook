package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"
)

type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (s *Server) handleToolCall(ctx context.Context, req Request) Result {
	var params callParams
	if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
		return errorResult(req.ID, CodeInvalidParams, "tools/call requires a tool name", nil, http.StatusBadRequest)
	}
	var spec *toolSpec
	for _, t := range catalog() {
		if t.Name == params.Name {
			cp := t
			spec = &cp
			break
		}
	}
	if spec == nil {
		return errorResult(req.ID, CodeInvalidParams, "unknown tool: "+params.Name, nil, http.StatusBadRequest)
	}
	if spec.write && !s.AllowWrite {
		return errorResult(req.ID, CodeInvalidParams,
			"write access is disabled in Outlook Go (Settings → AI access → allow changes)", nil, http.StatusForbidden)
	}

	args := params.Arguments
	if len(args) == 0 {
		args = []byte("{}")
	}
	out, err := s.runTool(ctx, spec.Name, args)
	if err != nil {
		s.Logf("mcp: tool %s failed: %v", spec.Name, err)
		text, _ := json.Marshal(map[string]any{"error": err.Error(), "tool": spec.Name})
		body, _ := json.Marshal(Response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"content": []any{map[string]any{"type": "text", "text": string(text)}},
			"isError": true,
		}})
		return Result{Status: http.StatusOK, Body: body, IsError: true}
	}
	s.Logf("mcp: tool %s ok", spec.Name)
	text, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return errorResult(req.ID, CodeInternalError, err.Error(), nil, http.StatusInternalServerError)
	}
	body, _ := json.Marshal(Response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": string(text)}},
		"structuredContent": structured(out),
		"isError":           false,
	}})
	return Result{Status: http.StatusOK, Body: body}
}

// structured wraps lists in an object: clients of the 2025 protocol versions
// reject any other structured content.
func structured(out any) any {
	if v := reflect.ValueOf(out); v.Kind() == reflect.Slice {
		if v.IsNil() {
			return map[string]any{"result": []any{}}
		}
		return map[string]any{"result": out}
	}
	return out
}

func decodeArgs(raw json.RawMessage, dst any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

func (s *Server) runTool(ctx context.Context, name string, args json.RawMessage) (any, error) {
	t := s.Tools
	if t == nil {
		return nil, fmt.Errorf("mail tools are not available")
	}
	switch name {
	case "list_accounts":
		return t.Accounts(ctx)

	case "list_folders":
		var a struct {
			Account string `json:"account"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		return t.Folders(ctx, a.Account)

	case "list_messages":
		var a struct {
			Account    string `json:"account"`
			Folder     string `json:"folder"`
			Query      string `json:"query"`
			UnreadOnly bool   `json:"unread_only"`
			Limit      int    `json:"limit"`
			Cursor     string `json:"cursor"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		return t.ListMessages(ctx, a.Account, a.Folder, a.Query, a.UnreadOnly, clamp(a.Limit, 25, 1, 100), a.Cursor)

	case "get_message":
		var a struct {
			Account string `json:"account"`
			Folder  string `json:"folder"`
			ID      string `json:"id"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		if strings.TrimSpace(a.ID) == "" {
			return nil, fmt.Errorf("id is required")
		}
		return t.GetMessage(ctx, a.Account, a.Folder, a.ID)

	case "list_events":
		var a struct {
			Account string `json:"account"`
			From    string `json:"from"`
			To      string `json:"to"`
			Limit   int    `json:"limit"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		from := time.Now()
		if a.From != "" {
			parsed, err := parseWhen(a.From)
			if err != nil {
				return nil, fmt.Errorf("from: %w", err)
			}
			from = parsed
		}
		to := from.Add(7 * 24 * time.Hour)
		if a.To != "" {
			parsed, err := parseWhen(a.To)
			if err != nil {
				return nil, fmt.Errorf("to: %w", err)
			}
			to = parsed
		}
		if !to.After(from) {
			return nil, fmt.Errorf("to must be after from")
		}
		return t.ListEvents(ctx, a.Account, from, to, clamp(a.Limit, 100, 1, 250))

	case "get_event":
		var a struct {
			Account string `json:"account"`
			ID      string `json:"id"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		return t.GetEvent(ctx, a.Account, a.ID)

	case "send_email":
		var a struct {
			Account string   `json:"account"`
			To      []string `json:"to"`
			Cc      []string `json:"cc"`
			Subject string   `json:"subject"`
			Body    string   `json:"body"`
			HTML    bool     `json:"html"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		if len(a.To) == 0 {
			return nil, fmt.Errorf("at least one recipient is required")
		}
		msg := SendRequest{Account: a.Account, To: a.To, Cc: a.Cc, Subject: a.Subject, Body: a.Body, BodyIsHTML: a.HTML}
		if err := t.Send(ctx, msg); err != nil {
			return nil, err
		}
		return map[string]any{"sent": true}, nil

	case "reply_message":
		var a struct {
			Account string `json:"account"`
			ID      string `json:"id"`
			Body    string `json:"body"`
			All     bool   `json:"all"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		if err := t.Reply(ctx, a.Account, a.ID, a.Body, a.All); err != nil {
			return nil, err
		}
		return map[string]any{"replied": true}, nil

	case "mark_read":
		var a struct {
			Account string `json:"account"`
			ID      string `json:"id"`
			Read    *bool  `json:"read"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		read := true
		if a.Read != nil {
			read = *a.Read
		}
		if err := t.MarkRead(ctx, a.Account, a.ID, read); err != nil {
			return nil, err
		}
		return map[string]any{"read": read}, nil

	case "move_message":
		var a struct {
			Account     string `json:"account"`
			ID          string `json:"id"`
			Destination string `json:"destination"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, err
		}
		if err := t.Move(ctx, a.Account, a.ID, a.Destination); err != nil {
			return nil, err
		}
		return map[string]any{"moved": true}, nil
	}
	return nil, fmt.Errorf("unknown tool %q", name)
}
