package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"outlookgo/internal/config"
	"outlookgo/internal/mcp"
	"strings"
)

// ensureMCPToken generates a bearer token when AI access is enabled without one.
func ensureMCPToken(settings *config.Settings) error {
	if !settings.MCP.Enabled || strings.TrimSpace(settings.MCP.Token) != "" {
		return nil
	}
	token, err := newMCPToken()
	if err != nil {
		return err
	}
	settings.MCP.Token = token
	return nil
}

func newMCPToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// handleMCPToken rotates the access token (Settings → AI access → Regenerate).
func (s *Server) handleMCPToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	token, err := newMCPToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.cfgMu.Lock()
	settings := s.cfg.EffectiveSettings()
	settings.MCP.Token = token
	err = s.cfg.SetSettings(settings)
	if err == nil {
		err = s.cfg.Save()
	}
	s.cfgMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "endpoint": s.mcpEndpoint()})
}

// handleMCPInfo reports the endpoint + whether access is enabled (the UI uses
// it to render the setup snippet).
func (s *Server) handleMCPInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("GET required"))
		return
	}
	settings := s.settingsSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":    settings.MCP.Enabled,
		"endpoint":   s.mcpEndpoint(),
		"token":      settings.MCP.Token,
		"allowWrite": settings.MCP.AllowWrite,
		"tools":      len(mcpToolNames(settings.MCP.AllowWrite)),
		"toolNames":  mcpToolNames(settings.MCP.AllowWrite),
	})
}

func mcpToolNames(allowWrite bool) []string {
	names := []string{"list_accounts", "list_folders", "list_messages", "get_message", "list_events", "get_event"}
	if allowWrite {
		names = append(names, "send_email", "reply_message", "mark_read", "move_message")
	}
	return names
}

// mcpEndpoint is the full URL agents connect to.
func (s *Server) mcpEndpoint() string {
	s.cfgMu.RLock()
	addr := s.listenAddr
	s.cfgMu.RUnlock()
	if addr == "" {
		addr = "127.0.0.1:8484"
	}
	return "http://" + addr + "/mcp"
}

// MCPStdio serves the Model Context Protocol over stdin/stdout using
// newline-delimited JSON-RPC messages. Logs go to stderr so stdout carries
// only protocol traffic.
func (s *Server) MCPStdio(ctx context.Context, in io.Reader, out io.Writer, allowWrite, force bool) error {
	settings := s.settingsSnapshot()
	if !settings.MCP.Enabled && !force {
		return fmt.Errorf("AI access is disabled — enable it in the app (Settings → AI access) or pass --force")
	}
	server := mcp.New(&mcpTools{s: s, max: settings.MCP.MaxResults}, Version, func(format string, args ...any) {
		log.Printf("mcp(stdio): "+format, args...)
	})
	server.AllowWrite = allowWrite

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		res := server.HandleMessage(ctx, line, nil)
		if res.Body == nil {
			continue // notifications get no reply
		}
		if _, err := out.Write(append(res.Body, '\n')); err != nil {
			return err
		}
	}
	return scanner.Err()
}
