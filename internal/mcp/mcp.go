// Package mcp implements a Model Context Protocol server for outlookgo.
//
// It speaks the 2026-07-28 revision of the protocol (stateless Streamable
// HTTP: one JSON-RPC message per POST, header/body validation) while still
// answering legacy clients that start with the initialize handshake.
//
// The package is transport-agnostic: Handle takes a raw JSON-RPC body and
// returns the HTTP status plus the response body, so the same code serves the
// local HTTP endpoint and the stdio transport.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Supported protocol versions, newest first. Clients on older revisions are
// answered in the legacy initialize style.
const (
	Version2026  = "2026-07-28"
	Version2025C = "2025-11-25"
	Version2025B = "2025-06-18"
	Version2025A = "2025-03-26"
)

// SupportedVersions is advertised during version negotiation.
var SupportedVersions = []string{Version2026, Version2025C, Version2025B, Version2025A}

// JSON-RPC error codes, including the MCP-specific range.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	CodeHeaderMismatch = -32020
)

// Error is a JSON-RPC error object.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%d: %s", e.Code, e.Message) }

// Request is an incoming JSON-RPC message.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is an outgoing JSON-RPC message.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Server speaks MCP over a Tools implementation.
type Server struct {
	Tools   Tools
	Version string // outlookgo version, reported in serverInfo
	Logf    func(format string, args ...any)
	// AllowWrite exposes the tools that change the mailbox (default: read-only).
	AllowWrite bool
}

// New builds a server around a tools implementation.
func New(tools Tools, version string, logf func(string, ...any)) *Server {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Server{Tools: tools, Version: version, Logf: logf}
}

// Result is what a tool call returns.
type Result struct {
	Status  int             // HTTP status (HTTP transport); 200 unless an error
	Body    json.RawMessage // response payload; nil for notifications
	IsError bool            // tool-level failure (JSON-RPC success, isError true)
}

// HandleMessage processes one JSON-RPC request or notification.
//
// headers may be nil (stdio transport). For the HTTP transport the modern
// metadata headers (MCP-Protocol-Version, Mcp-Method, Mcp-Name) are validated
// against the body when present.
func (s *Server) HandleMessage(ctx context.Context, body []byte, headers http.Header) Result {
	var req Request
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" {
		return errorResult(nil, CodeParseError, "invalid JSON-RPC request", nil, http.StatusBadRequest)
	}

	// Notifications carry no id and expect no response body.
	if len(req.ID) == 0 || string(req.ID) == "null" {
		return s.handleNotification(req)
	}

	if res, ok := s.validateHeaders(req, headers); !ok {
		return res
	}

	switch req.Method {
	case "initialize":
		return s.handleInitialize(req)
	case "ping":
		return resultFor(req.ID, map[string]any{})
	case "tools/list":
		return resultFor(req.ID, map[string]any{"tools": s.toolCatalog()})
	case "tools/call":
		return s.handleToolCall(ctx, req)
	case "resources/list":
		return resultFor(req.ID, map[string]any{"resources": []any{}})
	case "prompts/list":
		return resultFor(req.ID, map[string]any{"prompts": []any{}})
	case "logging/setLevel", "completions/complete":
		return resultFor(req.ID, map[string]any{})
	default:
		return errorResult(req.ID, CodeMethodNotFound, "method not found: "+req.Method, nil, http.StatusNotFound)
	}
}

func (s *Server) handleNotification(req Request) Result {
	switch {
	case strings.HasPrefix(req.Method, "notifications/"):
		// Accepted, nothing to do (stateless server).
		return Result{Status: http.StatusAccepted}
	default:
		return errorResult(nil, CodeInvalidRequest, "notifications must not expect a response", nil, http.StatusBadRequest)
	}
}

func (s *Server) handleInitialize(req Request) Result {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(req.Params, &params)

	// A client asking for an unknown version is offered the newest one that
	// still starts with this handshake; it decides whether it can use it.
	version := Version2025C
	if params.ProtocolVersion == "" {
		version = Version2026
	} else if supported(params.ProtocolVersion) {
		version = params.ProtocolVersion
	}
	return resultFor(req.ID, map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": "outlookgo", "version": s.Version, "title": "Outlook Go"},
		"instructions": "Tools for reading the signed-in Microsoft 365 / Outlook mailboxes and calendars " +
			"configured in Outlook Go. Read-only unless write access is explicitly enabled in the app; " +
			"results come from a local cache when it is fresh, so they may lag by the cache window.",
	})
}

// validateHeaders enforces the modern transport's header/body agreement. When
// the headers are absent the request is treated as a legacy client (allowed,
// like 2025-06-18 and earlier).
func (s *Server) validateHeaders(req Request, headers http.Header) (Result, bool) {
	if headers == nil {
		return Result{}, true
	}
	if v := headers.Get("MCP-Protocol-Version"); v != "" {
		if !supported(v) {
			return errorResult(req.ID, CodeInvalidParams, "unsupported protocol version: "+v,
				map[string]any{"supported": SupportedVersions}, http.StatusBadRequest), false
		}
	}
	if v := headers.Get("Mcp-Method"); v != "" && v != req.Method {
		return headerMismatch(req.ID, "Mcp-Method", v, req.Method), false
	}
	if v := headers.Get("Mcp-Name"); v != "" {
		name := bodyToolName(req)
		if name != "" && v != name {
			return headerMismatch(req.ID, "Mcp-Name", v, name), false
		}
	}
	return Result{}, true
}

func headerMismatch(id json.RawMessage, header, got, want string) Result {
	return errorResult(id, CodeHeaderMismatch,
		fmt.Sprintf("%s header value %q does not match body value %q", header, got, want),
		nil, http.StatusBadRequest)
}

func bodyToolName(req Request) string {
	var params struct {
		Name string `json:"name"`
		URI  string `json:"uri"`
	}
	_ = json.Unmarshal(req.Params, &params)
	if params.Name != "" {
		return params.Name
	}
	return params.URI
}

func supported(v string) bool {
	for _, s := range SupportedVersions {
		if s == v {
			return true
		}
	}
	return false
}

func resultFor(id json.RawMessage, result any) Result {
	body, err := json.Marshal(Response{JSONRPC: "2.0", ID: id, Result: result})
	if err != nil {
		return errorResult(id, CodeInternalError, err.Error(), nil, http.StatusInternalServerError)
	}
	return Result{Status: http.StatusOK, Body: body}
}

func errorResult(id json.RawMessage, code int, message string, data any, status int) Result {
	body, err := json.Marshal(Response{JSONRPC: "2.0", ID: id, Error: &Error{Code: code, Message: message, Data: data}})
	if err != nil {
		body = []byte(`{"jsonrpc":"2.0","error":{"code":-32603,"message":"internal error"}}`)
	}
	return Result{Status: status, Body: body, IsError: true}
}
