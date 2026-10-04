package server

import (
	"crypto/subtle"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"

	"outlookgo/internal/mcp"
)

// The MCP endpoint lets local AI agents read the mailbox. It is disabled by
// default, loopback-only (the server's host guard applies), and requires its
// own bearer token; write tools stay off unless explicitly enabled.

// handleMCP serves the MCP endpoint (POST only, per the 2026-07-28 revision).
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("the MCP endpoint only accepts POST"))
		return
	}
	settings := s.settingsSnapshot()
	if !settings.MCP.Enabled {
		writeErr(w, http.StatusForbidden, fmt.Errorf("AI access is disabled — enable it in Outlook Go under Settings → AI access"))
		return
	}
	token := strings.TrimSpace(settings.MCP.Token)
	if token == "" {
		writeErr(w, http.StatusForbidden, fmt.Errorf("no access token configured for AI access"))
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") ||
		subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(auth, "Bearer ")), []byte(token)) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="outlookgo"`)
		writeErr(w, http.StatusUnauthorized, fmt.Errorf("missing or invalid MCP access token"))
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	mcp.SetWriteEnabled(settings.MCP.AllowWrite)
	server := mcp.New(&mcpTools{s: s, max: settings.MCP.MaxResults}, Version, func(format string, args ...any) {
		log.Printf("mcp %s: "+format, append([]any{remotePeer(r)}, args...)...)
	})
	res := server.HandleMessage(r.Context(), body, r.Header)

	if res.Body == nil { // notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(res.Status)
	_, _ = w.Write(res.Body)
}

func remotePeer(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// --- tools implementation ---

// --- write tools (only reachable when write access is enabled) ---

// --- settings helpers ---

// --- stdio transport (for agents that spawn a local process) ---
