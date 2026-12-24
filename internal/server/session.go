package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"runtime"
	"strings"

	"outlookgo/internal/auth"
)

// Version is reported by /api/session; cmdServe overrides it with the build version.
var Version = "dev"

// newSessionToken creates the per-process API token.
func newSessionToken() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic("server: cannot generate session token: " + err.Error())
	}
	return hex.EncodeToString(buf)
}

// SessionToken exposes the token (used by cmdServe output and tests).
func (s *Server) SessionToken() string { return s.token }

// secure wraps the mux with host/origin validation, the API session token and
// standard security headers.
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		setSecurityHeaders(h)

		// DNS-rebinding / remote-access guard: only loopback hosts unless the
		// operator explicitly bound the server elsewhere.
		if !s.allowRemote && !isLoopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		// Cross-origin browser requests are rejected (CSRF).
		if origin := r.Header.Get("Origin"); origin != "" && !sameOrigin(origin, r.Host) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		// Every API call except the session bootstrap needs the token.
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/session" {
			tok := r.Header.Get("X-Auth-Token")
			if subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) != 1 {
				writeErr(w, http.StatusUnauthorized, errUnauthorized)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type authError struct{}

func (authError) Error() string { return "missing or invalid session token" }

var errUnauthorized = authError{}

func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func sameOrigin(origin, host string) bool {
	origin = strings.TrimSuffix(origin, "/")
	for _, scheme := range []string{"http://", "https://"} {
		if strings.HasPrefix(origin, scheme) {
			rest := strings.TrimPrefix(origin, scheme)
			return strings.EqualFold(rest, host)
		}
	}
	return false
}

// handleSession bootstraps the API token for the UI. Reading the response is
// only possible from the app's own origin (no CORS headers are sent), so a
// malicious page cannot obtain the token.
func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	accounts := s.accountSnapshot()
	loggedIn := false
	for i := range accounts {
		if _, err := auth.LoadToken(accounts[i].Key()); err == nil {
			loggedIn = true
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":    s.token,
		"version":  Version,
		"accounts": len(accounts),
		"loggedIn": loggedIn,
		"platform": runtime.GOOS,
	})
}

// setSecurityHeaders applies the same rules to the web app and the desktop
// window. Remote pictures are allowed here because message frames inherit this
// policy; each frame blocks them itself unless the user asks for them.
func setSecurityHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy",
		"default-src 'self'; img-src 'self' data: https: http:; style-src 'self' 'unsafe-inline'; "+
			"script-src 'self'; connect-src 'self'; frame-src 'self' about: data: blob:; "+
			"base-uri 'none'; form-action 'none'")
}
