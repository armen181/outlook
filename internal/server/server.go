// Package server provides the local Outlook-style web app: a JSON API over the
// Graph/IMAP layers plus an embedded single-page UI.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"outlookgo/internal/config"
)

//go:embed assets
var assets embed.FS

// Server serves the web UI and API for the configured accounts.
type Server struct {
	cfg          *config.Config
	mux          *http.ServeMux
	cacheDir     string
	syncInterval time.Duration

	// address the server is reachable at (for the MCP endpoint URL)
	listenAddr string
	// mcpToggle is called when AI access is switched on/off (desktop shell
	// starts/stops the loopback MCP listener there).
	mcpToggle func(bool)

	// calendar refresh bookkeeping (stale-while-revalidate)
	calMu         sync.Mutex
	calRefreshing map[string]bool

	token       string
	allowRemote bool

	cfgMu    sync.RWMutex
	mu       sync.Mutex
	lastSync map[string]time.Time

	authMu       sync.Mutex
	authSessions map[string]*authSession
}

// New creates a server for the given configuration.
func New(cfg *config.Config) *Server {
	cacheDir := ""
	if dir, err := config.Dir(); err == nil {
		cacheDir = filepath.Join(dir, "cache")
	}
	s := &Server{
		cfg:           cfg,
		mux:           http.NewServeMux(),
		cacheDir:      cacheDir,
		syncInterval:  5 * time.Minute,
		calRefreshing: map[string]bool{},
		lastSync:      map[string]time.Time{},
		token:         newSessionToken(),
		authSessions:  map[string]*authSession{},
	}
	s.routes()
	return s
}

// SetSyncInterval overrides the background calendar sync interval (tests).
func (s *Server) SetSyncInterval(d time.Duration) { s.syncInterval = d }

// SetAllowRemote permits non-loopback Host headers (used when binding far).
func (s *Server) SetAllowRemote(v bool) { s.allowRemote = v }

// Handler returns the HTTP handler (used by tests and Run).
func (s *Server) Handler() http.Handler { return s.secure(s.mux) }

func (s *Server) routes() {
	s.mux.HandleFunc("/api/session", s.handleSession)
	s.mux.HandleFunc("/api/accounts", s.handleAccounts)
	s.mux.HandleFunc("/api/settings", s.handleSettings)
	s.mux.HandleFunc("/api/auth/device/start", s.handleAuthDeviceStart)
	s.mux.HandleFunc("/api/auth/device/status", s.handleAuthDeviceStatus)
	s.mux.HandleFunc("/api/auth/pkce/start", s.handleAuthPKCEStart)
	s.mux.HandleFunc("/api/auth/app/start", s.handleAuthAppStart)
	s.mux.HandleFunc("/api/auth/capture", s.handleAuthCapture)
	s.mux.HandleFunc("/api/auth/imap", s.handleAuthIMAP)
	s.mux.HandleFunc("/api/auth/providers", s.handleAuthProviders)
	s.mux.HandleFunc("/api/auth/open", s.handleAuthOpen)
	s.mux.HandleFunc("/api/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("/api/auth/default", s.handleAuthDefault)
	s.mux.HandleFunc("/api/mail/folders", s.handleFolders)
	s.mux.HandleFunc("/api/mail/messages", s.handleMessages)
	s.mux.HandleFunc("/api/contacts/suggest", s.handleContactSuggest)
	s.mux.HandleFunc("/api/mcp/info", s.handleMCPInfo)
	s.mux.HandleFunc("/api/mcp/token", s.handleMCPToken)
	s.mux.HandleFunc("/mcp", s.handleMCP)
	s.mux.HandleFunc("/api/mail/message", s.handleMessage)
	s.mux.HandleFunc("/api/mail/action", s.handleAction)
	s.mux.HandleFunc("/api/mail/send", s.handleSend)
	s.mux.HandleFunc("/api/mail/reply", s.handleReply)
	s.mux.HandleFunc("/api/mail/forward", s.handleForward)
	s.mux.HandleFunc("/api/mail/attachments", s.handleAttachments)
	s.mux.HandleFunc("/api/mail/attachment", s.handleAttachmentDownload)
	s.mux.HandleFunc("/api/calendar", s.handleCalendarRange)
	s.mux.HandleFunc("/api/calendar/events", s.handleCalendarEvent)
	s.mux.HandleFunc("/api/calendar/respond", s.handleCalendarRespond)
	s.mux.HandleFunc("/api/calendar/sync", s.handleCalendarSync)
	s.mux.HandleFunc("/", s.handleStatic)
}

// Run serves the app on addr until ctx is cancelled or a signal arrives.
func (s *Server) Run(ctx context.Context, addr string) error {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		if host != "" && !isLoopbackHost(host) {
			s.SetAllowRemote(true)
		}
	}
	// Remember where we are reachable (the MCP endpoint is shown in settings).
	s.listenAddr = addr

	// Drop cache files nobody has touched for a while (offline message copies,
	// old folder listings) so the cache directory stays bounded.
	s.pruneMailCache(120 * 24 * time.Hour)

	srv := &http.Server{
		Addr:              addr,
		Handler:           s.secure(s.mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	go s.backgroundSync(ctx)

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	return dec.Decode(v)
}

func isGraph(acct *config.Account) bool {
	return acct.Protocol == config.ProtocolGraph
}

// --- static UI ---

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	// The Entra loopback redirect for the web PKCE flow lands on "/" (the only
	// path accepted for public clients), so intercept OAuth callbacks here.
	if r.URL.Query().Get("code") != "" || r.URL.Query().Get("error") != "" {
		if s.handlePKCECallback(w, r) {
			return
		}
	}

	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		p = "index.html"
	}
	contentTypes := map[string]string{
		".html": "text/html; charset=utf-8",
		".css":  "text/css; charset=utf-8",
		".js":   "text/javascript; charset=utf-8",
		".svg":  "image/svg+xml",
		".png":  "image/png",
	}
	// SPA fallback: unknown paths serve index.html.
	if _, err := fs.Stat(assets, "assets/"+p); err != nil {
		p = "index.html"
	}
	data, err := fs.ReadFile(assets, "assets/"+p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctype := contentTypes[filepath.Ext(p)]
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// --- accounts ---

// --- background calendar sync ---
