package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"outlookgo/internal/config"
	"outlookgo/internal/mcp"
)

// mcpRequest posts a JSON-RPC message to the MCP endpoint with an optional token.
func mcpRequest(t *testing.T, s *Server, body string, token string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	req.Host = "127.0.0.1:8484"
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func enableMCP(t *testing.T, s *Server, token string, allowWrite bool) {
	t.Helper()
	s.cfgMu.Lock()
	settings := s.cfg.EffectiveSettings()
	settings.MCP.Enabled = true
	settings.MCP.Token = token
	settings.MCP.AllowWrite = allowWrite
	if err := s.cfg.SetSettings(settings); err != nil {
		s.cfgMu.Unlock()
		t.Fatal(err)
	}
	s.cfgMu.Unlock()
}

func TestMCPDisabledByDefault(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	rec := mcpRequest(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("MCP must be off by default, got %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "AI access is disabled") {
		t.Errorf("unhelpful error: %s", rec.Body.String())
	}
}

func TestMCPRequiresToken(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	enableMCP(t, s, "s3cret-token-value", false)

	if rec := mcpRequest(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token should be 401, got %d", rec.Code)
	}
	if rec := mcpRequest(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "wrong-token", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token should be 401, got %d", rec.Code)
	}
	rec := mcpRequest(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "s3cret-token-value", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token should work, got %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Result.Tools) == 0 || resp.Result.Tools[0].Name == "" {
		t.Fatalf("no tools advertised: %s", rec.Body.String())
	}
	// Write tools stay hidden while writes are off.
	for _, tl := range resp.Result.Tools {
		if tl.Name == "send_email" {
			t.Fatalf("write tools must not be advertised: %s", rec.Body.String())
		}
	}
}

func TestMCPToolsReadMailbox(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	enableMCP(t, s, "token-abcdefghijklmnop", false)

	// list_messages goes through the same fetching layer as the UI.
	body := `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"list_messages","arguments":{"folder":"inbox","limit":5}}}`
	rec := mcpRequest(t, s, body, "token-abcdefghijklmnop", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d (%s)", rec.Code, rec.Body.String())
	}
	out := rec.Body.String()
	if !strings.Contains(out, "msg1") || !strings.Contains(out, "Quarterly report") {
		t.Fatalf("tool result = %s", out)
	}

	// get_message returns the body text.
	body = `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"get_message","arguments":{"id":"msg1"}}}`
	rec = mcpRequest(t, s, body, "token-abcdefghijklmnop", nil)
	if !strings.Contains(rec.Body.String(), "Hello") {
		t.Fatalf("message body missing: %s", rec.Body.String())
	}

	// Folders and events are exposed too.
	body = `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"list_folders","arguments":{}}}`
	if rec := mcpRequest(t, s, body, "token-abcdefghijklmnop", nil); !strings.Contains(rec.Body.String(), "Inbox") {
		t.Fatalf("folders = %s", rec.Body.String())
	}
	body = `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"list_events","arguments":{"from":"2026-02-01","to":"2026-02-28"}}}`
	if rec := mcpRequest(t, s, body, "token-abcdefghijklmnop", nil); !strings.Contains(rec.Body.String(), "Standup") {
		t.Fatalf("events = %s", rec.Body.String())
	}
}

func TestMCPWriteToolsGated(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	enableMCP(t, s, "token-abcdefghijklmnop", false)

	body := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"mark_read","arguments":{"id":"msg1","read":true}}}`
	rec := mcpRequest(t, s, body, "token-abcdefghijklmnop", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("write call should be refused, got %d (%s)", rec.Code, rec.Body.String())
	}

	// With writes enabled the tool is advertised and callable.
	enableMCP(t, s, "token-abcdefghijklmnop", true)
	rec = mcpRequest(t, s, body, "token-abcdefghijklmnop", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"isError":true`) {
		t.Fatalf("write call should succeed, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestMCPRejectsCrossOriginAndBadMethods(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	enableMCP(t, s, "token-abcdefghijklmnop", false)

	// Browser cross-origin requests stay blocked by the origin guard.
	rec := mcpRequest(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "token-abcdefghijklmnop",
		map[string]string{"Origin": "https://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin request must be rejected, got %d", rec.Code)
	}

	// Only POST is served on the MCP endpoint.
	req := httptest.NewRequest("GET", "/mcp", nil)
	req.Host = "127.0.0.1:8484"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Fatalf("GET should be 405 with Allow: POST, got %d (%v)", w.Code, w.Header())
	}
}

func TestMCPEnablingMintsToken(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)

	code, body := doJSON(t, h, "PUT", "/api/settings", map[string]any{
		"mcp": map[string]any{"enabled": true},
	})
	if code != 200 {
		t.Fatalf("settings code = %d", code)
	}
	settings, _ := body["settings"].(map[string]any)
	mcpSection, _ := settings["mcp"].(map[string]any)
	token, _ := mcpSection["token"].(string)
	if len(token) < 20 {
		t.Fatalf("enabling AI access should mint a token, got %q", token)
	}

	// The info endpoint reports the endpoint URL and tool list.
	_, info := doJSON(t, h, "GET", "/api/mcp/info", nil)
	if info["enabled"] != true {
		t.Fatalf("info = %v", info)
	}
	endpoint, _ := info["endpoint"].(string)
	if !strings.HasSuffix(endpoint, "/mcp") {
		t.Fatalf("endpoint = %q", endpoint)
	}

	// Rotating the token invalidates the old one.
	_, rotated := doJSON(t, h, "POST", "/api/mcp/token", nil)
	newToken, _ := rotated["token"].(string)
	if newToken == "" || newToken == token {
		t.Fatalf("rotation failed: %v", rotated)
	}
	if rec := mcpRequest(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, token, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the old token must stop working, got %d", rec.Code)
	}
	if rec := mcpRequest(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, newToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("the new token must work, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestMCPSettingsValidation(t *testing.T) {
	c := &config.Config{}
	if err := c.SetSettings(config.Settings{MCP: config.MCPSettings{Enabled: true, Token: "short"}}); err == nil {
		t.Error("a too-short token should be rejected")
	}
	if err := c.SetSettings(config.Settings{MCP: config.MCPSettings{Enabled: true, Token: strings.Repeat("a", 32)}}); err != nil {
		t.Errorf("valid token rejected: %v", err)
	}
	defaults := config.DefaultSettings()
	if defaults.MCP.Enabled {
		t.Error("AI access must be disabled by default")
	}
	if defaults.MCP.MaxResults != 50 {
		t.Errorf("default max results = %d", defaults.MCP.MaxResults)
	}
	_ = mcp.Version2026
}
