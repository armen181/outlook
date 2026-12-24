package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeTools struct {
	sent    *SendRequest
	replies int
}

func (f *fakeTools) Accounts(context.Context) ([]AccountInfo, error) {
	return []AccountInfo{{Email: "a@example.com", Protocol: "graph", Default: true}}, nil
}

func (f *fakeTools) Folders(context.Context, string) ([]FolderInfo, error) {
	return []FolderInfo{{ID: "inbox", Name: "Inbox", Unread: 3, Total: 9}}, nil
}

func (f *fakeTools) ListMessages(_ context.Context, account, folder, query string, unread bool, limit int, cursor string) (*MessagePage, error) {
	return &MessagePage{
		Folder:   folder,
		Next:     "cursor-2",
		Messages: []MessageInfo{{ID: "m1", From: "b@example.com", Subject: "Hi " + query, Date: "2026-01-01T00:00:00Z"}},
	}, nil
}

func (f *fakeTools) GetMessage(context.Context, string, string, string) (*MessageInfo, error) {
	return &MessageInfo{ID: "m1", Subject: "Hi", BodyText: "hello"}, nil
}

func (f *fakeTools) ListEvents(context.Context, string, time.Time, time.Time, int) ([]EventInfo, error) {
	return []EventInfo{{ID: "e1", Subject: "Standup"}}, nil
}

func (f *fakeTools) GetEvent(context.Context, string, string) (*EventInfo, error) {
	return &EventInfo{ID: "e1", Subject: "Standup"}, nil
}

func (f *fakeTools) Send(_ context.Context, req SendRequest) error { f.sent = &req; return nil }
func (f *fakeTools) Reply(context.Context, string, string, string, bool) error {
	f.replies++
	return nil
}
func (f *fakeTools) MarkRead(context.Context, string, string, bool) error { return nil }
func (f *fakeTools) Move(context.Context, string, string, string) error   { return nil }

func call(t *testing.T, s *Server, method string, params any, headers http.Header) map[string]any {
	t.Helper()
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		raw, _ := json.Marshal(params)
		body["params"] = json.RawMessage(raw)
	}
	raw, _ := json.Marshal(body)
	res := s.HandleMessage(context.Background(), raw, headers)
	if res.Body == nil {
		t.Fatalf("%s returned no body (status %d)", method, res.Status)
	}
	var out map[string]any
	if err := json.Unmarshal(res.Body, &out); err != nil {
		t.Fatalf("bad response: %v (%s)", err, res.Body)
	}
	out["_status"] = res.Status // int, so it compares against http status constants
	return out
}

func newTestServer() *Server {
	return New(&fakeTools{}, "test", nil)
}

func TestInitializeAndCapabilities(t *testing.T) {
	s := newTestServer()
	res := call(t, s, "initialize", map[string]any{"protocolVersion": Version2026, "capabilities": map[string]any{}}, nil)
	result, _ := res["result"].(map[string]any)
	if result["protocolVersion"] != Version2026 {
		t.Fatalf("protocolVersion = %v", result)
	}
	info, _ := result["serverInfo"].(map[string]any)
	if info["name"] != "outlookgo" {
		t.Fatalf("serverInfo = %v", info)
	}
	if _, ok := result["capabilities"].(map[string]any)["tools"]; !ok {
		t.Fatalf("tools capability missing: %v", result["capabilities"])
	}
}

func TestProtocolVersionNegotiation(t *testing.T) {
	for asked, want := range map[string]string{
		Version2026: Version2026, "2025-11-25": "2025-11-25", Version2025B: Version2025B,
		// Unknown versions are answered with one the server speaks.
		"2024-11-05": Version2025C, "1999-01-01": Version2025C,
	} {
		res := call(t, newTestServer(), "initialize", map[string]any{"protocolVersion": asked}, nil)
		result, _ := res["result"].(map[string]any)
		if result["protocolVersion"] != want {
			t.Errorf("asked for %s: got %v, want %s", asked, res, want)
		}
	}
	res := call(t, newTestServer(), "tools/list", nil, http.Header{"Mcp-Protocol-Version": {"1999-01-01"}})
	if res["error"] == nil || res["_status"] != 400 {
		t.Errorf("an unsupported version header must be refused: %v", res)
	}
}

func TestToolsListHidesWriteTools(t *testing.T) {
	s := newTestServer()
	res := call(t, s, "tools/list", nil, nil)
	names := toolNames(res)
	for _, want := range []string{"list_messages", "get_message", "list_events"} {
		if !contains(names, want) {
			t.Errorf("missing read tool %q in %v", want, names)
		}
	}
	if contains(names, "send_email") {
		t.Errorf("write tools must be hidden while writes are disabled: %v", names)
	}

	s.AllowWrite = true
	res = call(t, s, "tools/list", nil, nil)
	if !contains(toolNames(res), "send_email") {
		t.Errorf("write tools should be listed when enabled: %v", toolNames(res))
	}
}

func TestToolCallListMessages(t *testing.T) {
	s := newTestServer()
	res := call(t, s, "tools/call", map[string]any{
		"name":      "list_messages",
		"arguments": map[string]any{"folder": "inbox", "query": "jira", "limit": 5},
	}, nil)
	result, _ := res["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("unexpected error result: %v", res)
	}
	text, _ := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "Hi jira") {
		t.Fatalf("tool content = %q", text)
	}
}

func TestWriteToolBlockedWithoutPermission(t *testing.T) {
	s := newTestServer()
	res := call(t, s, "tools/call", map[string]any{
		"name":      "send_email",
		"arguments": map[string]any{"to": []string{"x@example.com"}, "subject": "s", "body": "b"},
	}, nil)
	if res["error"] == nil || res["_status"] != http.StatusForbidden {
		t.Fatalf("write tool should be refused: %v", res)
	}
}

func TestUnknownMethodAndTool(t *testing.T) {
	s := newTestServer()
	if res := call(t, s, "does/not/exist", nil, nil); res["error"] == nil {
		t.Fatalf("unknown method should error: %v", res)
	}
	if res := call(t, s, "tools/call", map[string]any{"name": "nope"}, nil); res["error"] == nil {
		t.Fatalf("unknown tool should error: %v", res)
	}
}

func TestHeaderValidation(t *testing.T) {
	s := newTestServer()

	// Matching headers pass.
	h := http.Header{}
	h.Set("MCP-Protocol-Version", Version2026)
	h.Set("Mcp-Method", "tools/call")
	h.Set("Mcp-Name", "list_messages")
	res := call(t, s, "tools/call", map[string]any{"name": "list_messages", "arguments": map[string]any{}}, h)
	if res["error"] != nil {
		t.Fatalf("matching headers must pass: %v", res)
	}

	// Mismatched Mcp-Name is rejected with HeaderMismatch.
	h.Set("Mcp-Name", "other_tool")
	res = call(t, s, "tools/call", map[string]any{"name": "list_messages", "arguments": map[string]any{}}, h)
	errObj, _ := res["error"].(map[string]any)
	if errObj == nil || errObj["code"] != float64(CodeHeaderMismatch) || res["_status"] != 400 {
		t.Fatalf("header mismatch not detected: %v", res)
	}

	// Unsupported protocol version header.
	h2 := http.Header{}
	h2.Set("MCP-Protocol-Version", "1900-01-01")
	res = call(t, s, "tools/list", nil, h2)
	if res["error"] == nil || res["_status"] != 400 {
		t.Fatalf("unsupported header version must be rejected: %v", res)
	}
}

func TestNotificationsAreAccepted(t *testing.T) {
	s := newTestServer()
	raw := []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	res := s.HandleMessage(context.Background(), raw, nil)
	if res.Status != http.StatusAccepted || res.Body != nil {
		t.Fatalf("notification = %+v", res)
	}
}

func toolNames(res map[string]any) []string {
	result, _ := res["result"].(map[string]any)
	list, _ := result["tools"].([]any)
	out := make([]string, 0, len(list))
	for _, t := range list {
		if m, ok := t.(map[string]any); ok {
			out = append(out, m["name"].(string))
		}
	}
	return out
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestStructuredContentIsAlwaysAnObject(t *testing.T) {
	s := newTestServer()
	for _, tool := range []string{"list_accounts", "list_folders", "list_events", "list_messages"} {
		res := call(t, s, "tools/call", map[string]any{"name": tool, "arguments": map[string]any{}}, nil)
		result, _ := res["result"].(map[string]any)
		if _, ok := result["structuredContent"].(map[string]any); !ok {
			t.Errorf("%s: structuredContent is %T, which clients of the 2025 versions reject", tool, result["structuredContent"])
		}
	}
}
