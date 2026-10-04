package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// internalRecorder captures a handler response without a network socket.
type internalRecorder struct {
	status int
	header http.Header
	body   bytes.Buffer
}

func newInternalRecorder() *internalRecorder {
	return &internalRecorder{status: http.StatusOK, header: http.Header{}}
}

func (r *internalRecorder) Header() http.Header         { return r.header }
func (r *internalRecorder) WriteHeader(code int)        { r.status = code }
func (r *internalRecorder) Write(b []byte) (int, error) { return r.body.Write(b) }

// In-process access to the app's own handlers: the desktop shell's background
// components (mail watcher, tray actions) call these instead of talking to
// themselves over HTTP.

// InternalGet runs a GET against the app handler in-process (no socket) and
// decodes the JSON body. Used by the desktop shell's background watcher.
func (s *Server) InternalGet(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1"+path, nil)
	if err != nil {
		return err
	}
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("X-Auth-Token", s.token)
	rec := newInternalRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.status != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", path, rec.status)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(rec.body.Bytes(), out)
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

// SetMCPToggle installs a callback fired when AI access is switched on/off.
func (s *Server) SetMCPToggle(fn func(enabled bool)) {
	s.mcpToggle = fn
}

// InternalPost runs a POST against the app handler in-process (no socket).
func (s *Server) InternalPost(ctx context.Context, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1"+path, body)
	if err != nil {
		return err
	}
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("X-Auth-Token", s.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := newInternalRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.status != http.StatusOK && rec.status != http.StatusAccepted {
		return fmt.Errorf("%s: HTTP %d: %s", path, rec.status, strings.TrimSpace(rec.body.String()))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(rec.body.Bytes(), out)
}

// InternalGetRaw runs a GET in-process and returns the raw body plus its
// content type (used by the native UI for attachment downloads).
func (s *Server) InternalGetRaw(ctx context.Context, path string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1"+path, nil)
	if err != nil {
		return nil, "", err
	}
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("X-Auth-Token", s.token)
	rec := newInternalRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.status != http.StatusOK {
		return nil, "", fmt.Errorf("%s: HTTP %d", path, rec.status)
	}
	return rec.body.Bytes(), rec.header.Get("Content-Type"), nil
}

// InternalDo performs an in-process request with an arbitrary method.
func (s *Server) InternalDo(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1"+path, body)
	if err != nil {
		return err
	}
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("X-Auth-Token", s.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := newInternalRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.status != http.StatusOK && rec.status != http.StatusAccepted {
		return fmt.Errorf("%s: HTTP %d: %s", path, rec.status, strings.TrimSpace(rec.body.String()))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(rec.body.Bytes(), out)
}

// SchemeHandler answers outlookgo:// requests from the desktop window: the
// UI and its API are served in-process, so no HTTP socket is opened at all.
// URIs look like outlookgo://app/index.html or outlookgo://app/api/… .
func (s *Server) SchemeHandler(ctx context.Context) func(method, uri string, body []byte, finish func(status int, mime string, body []byte)) {
	static := s.assetHandler()
	return func(method, uri string, body []byte, finish func(int, string, []byte)) {
		path := uri
		if i := strings.Index(path, "://"); i >= 0 {
			path = path[i+3:]
			if j := strings.Index(path, "/"); j >= 0 {
				path = path[j:] // drop the host, keep the path
			} else {
				path = "/"
			}
		}
		// The query string matters for API calls (search, filters, paging); only
		// static asset lookups ignore it.
		fullPath := path
		if q := strings.Index(path, "?"); q >= 0 {
			path = path[:q]
		}
		if path == "" || path == "/" {
			path = "/index.html"
		}

		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1"+fullPath, reader)
		if err != nil {
			finish(http.StatusBadRequest, "text/plain", []byte(err.Error()))
			return
		}
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:0"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		// Only this window can issue outlookgo:// requests, so the session
		// token is attached here instead of trusting the page (which still
		// bootstraps and sends its own for the HTTP transport).
		req.Header.Set("X-Auth-Token", s.token)

		rec := newInternalRecorder()
		if strings.HasPrefix(path, "/api/") || path == "/mcp" {
			s.Handler().ServeHTTP(rec, req)
		} else {
			staticReq := req.Clone(ctx)
			staticReq.URL.Path = path
			staticReq.URL.RawQuery = ""
			static.ServeHTTP(rec, staticReq)
		}
		contentType := rec.header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		finish(rec.status, contentType, rec.body.Bytes())
	}
}

// assetHandler serves the embedded UI files (index.html, app.css, app.js).
func (s *Server) assetHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		data, err := assets.ReadFile("assets/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch {
		case strings.HasSuffix(name, ".html"):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case strings.HasSuffix(name, ".css"):
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case strings.HasSuffix(name, ".js"):
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
		}
		_, _ = w.Write(data)
	})
}
