package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"outlookgo/internal/config"
	"runtime/debug"
	"strings"
)

// In-process access to the app's own handlers: the desktop window and its
// background components (mail watcher, tray actions) call these instead of
// talking to themselves over HTTP.

// internalRecorder captures a handler response without a network socket.
type internalRecorder struct {
	status int
	header http.Header
	body   bytes.Buffer
}

func (r *internalRecorder) Header() http.Header         { return r.header }
func (r *internalRecorder) WriteHeader(code int)        { r.status = code }
func (r *internalRecorder) Write(b []byte) (int, error) { return r.body.Write(b) }

// serveInternal answers one request in-process. The session token is attached
// here: only this process can get this far.
func (s *Server) serveInternal(ctx context.Context, h http.Handler, method, path string, body []byte) (rec *internalRecorder, err error) {
	rec = &internalRecorder{status: http.StatusOK, header: http.Header{}}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1"+path, reader)
	if err != nil {
		return nil, err
	}
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("X-Auth-Token", s.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// net/http recovers panics of its handlers; without a socket that is up to
	// us, or one bad message would end the whole application.
	defer func() {
		if p := recover(); p != nil {
			if p != http.ErrAbortHandler {
				log.Printf("panic serving %s %s: %v\n%s", method, req.URL.Path, p, debug.Stack())
			}
			rec, err = nil, fmt.Errorf("internal error while serving %s", req.URL.Path)
		}
	}()
	h.ServeHTTP(rec, req)
	return rec, nil
}

func (s *Server) callInternal(ctx context.Context, method, path string, payload, out any) error {
	var body []byte
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return err
		}
	}
	rec, err := s.serveInternal(ctx, s.Handler(), method, path, body)
	if err != nil {
		return err
	}
	if rec.status != http.StatusOK && rec.status != http.StatusAccepted {
		return fmt.Errorf("%s: HTTP %d: %s", path, rec.status, strings.TrimSpace(rec.body.String()))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(rec.body.Bytes(), out)
}

// InternalGet runs a GET against the app handler in-process (no socket) and
// decodes the JSON body.
func (s *Server) InternalGet(ctx context.Context, path string, out any) error {
	return s.callInternal(ctx, http.MethodGet, path, nil, out)
}

// InternalPost runs a POST against the app handler in-process (no socket).
func (s *Server) InternalPost(ctx context.Context, path string, payload any, out any) error {
	return s.callInternal(ctx, http.MethodPost, path, payload, out)
}

// MCPHandler serves only the MCP endpoint (no UI, no other API) so the
// desktop app can expose it on a loopback port while AI access is enabled.
func (s *Server) MCPHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleMCP)
	return s.secure(mux)
}

// SetMCPAddr records the address the MCP endpoint is reachable at (shown in
// Settings → AI access).
func (s *Server) SetMCPAddr(addr string) {
	s.cfgMu.Lock()
	s.listenAddr = addr
	s.cfgMu.Unlock()
}

// OnSettingsChange installs a callback that runs after settings were saved,
// before the request is answered.
func (s *Server) OnSettingsChange(fn func(old, now config.Settings)) { s.settingsHook = fn }

// Settings returns the effective settings.
func (s *Server) Settings() config.Settings { return s.settingsSnapshot() }

// AccountRefs lists the configured accounts (email addresses) and tells which
// of them have a calendar.
func (s *Server) AccountRefs() (emails []string, hasCalendar map[string]bool) {
	hasCalendar = map[string]bool{}
	for _, a := range s.accountSnapshot() {
		emails = append(emails, a.Email)
		hasCalendar[a.Email] = isGraph(&a)
	}
	return emails, hasCalendar
}

// SchemeHandler answers outlookgo:// requests from the desktop window: the
// UI and its API are served in-process, so no HTTP socket is opened at all.
// URIs look like outlookgo://app/index.html or outlookgo://app/api/… .
func (s *Server) SchemeHandler(
	ctx context.Context,
) func(method, uri string, body []byte, finish func(status int, header http.Header, body []byte)) {
	api, static := s.Handler(), s.assetHandler()
	return func(method, uri string, body []byte, finish func(int, http.Header, []byte)) {
		path := uri
		if i := strings.Index(path, "://"); i >= 0 {
			path = path[i+3:]
			if j := strings.Index(path, "/"); j >= 0 {
				path = path[j:] // drop the host, keep the path
			} else {
				path = "/"
			}
		}
		handler := static
		if strings.HasPrefix(path, "/api/") {
			handler = api
		}
		rec, err := s.serveInternal(ctx, handler, method, path, body)
		if err != nil {
			message, _ := json.Marshal(map[string]string{"error": err.Error()})
			finish(http.StatusInternalServerError, http.Header{"Content-Type": {"application/json"}}, message)
			return
		}
		if rec.header.Get("Content-Type") == "" {
			rec.header.Set("Content-Type", "application/octet-stream")
		}
		finish(rec.status, rec.header, rec.body.Bytes())
	}
}

// assetHandler serves the embedded UI files (index.html, app.css, app.js).
func (s *Server) assetHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w.Header())
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		data, err := assets.ReadFile("assets/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", assetType(name))
		_, _ = w.Write(data)
	})
}
