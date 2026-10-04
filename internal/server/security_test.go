package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"outlookgo/internal/config"
	"strings"
	"sync"
	"testing"
)

// mockAuthority emulates the Entra endpoints for web login tests.
type mockAuthority struct {
	mu             sync.Mutex
	srv            *httptest.Server
	tokenResponses []map[string]any
}

func newMockAuthority(t *testing.T) *mockAuthority {
	t.Helper()
	m := &mockAuthority{}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/devicecode"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code": "DEV", "user_code": "CODE-42",
				"verification_uri": "https://example.com/devicelogin",
				"message":          "Sign in", "expires_in": 60, "interval": 1,
			})
		case strings.HasSuffix(r.URL.Path, "/token"):
			m.mu.Lock()
			defer m.mu.Unlock()
			if len(m.tokenResponses) == 0 {
				http.Error(w, "no responses", http.StatusInternalServerError)
				return
			}
			resp := m.tokenResponses[0]
			m.tokenResponses = m.tokenResponses[1:]
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockAuthority) queue(responses ...map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokenResponses = append(m.tokenResponses, responses...)
}

func successToken() map[string]any {
	return map[string]any{
		"access_token": "WEB-ACCESS", "refresh_token": "WEB-REFRESH",
		"token_type": "Bearer", "scope": "Mail.ReadWrite", "expires_in": 3600,
	}
}

func tokenKey(email string) string {
	a := config.Account{Email: email}
	return a.Key()
}

func TestSessionBootstrapAndTokenEnforcement(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	// Bootstrap works without a token, from a loopback host.
	rec := doRawNoAuth(t, s, "GET", "/api/session")
	if rec.Code != 200 {
		t.Fatalf("session code = %d", rec.Code)
	}
	var sess map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatal(err)
	}
	if sess["token"] != s.SessionToken() || sess["loggedIn"] != true {
		t.Fatalf("session = %v", sess)
	}

	// All other API calls require the token.
	if rec := doRawNoAuth(t, s, "GET", "/api/accounts"); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token code = %d", rec.Code)
	}
	rec = doRawNoAuth(t, s, "GET", "/api/accounts")
	_ = rec
	req := httptest.NewRequest("GET", "/api/accounts", nil)
	req.Host = "127.0.0.1:8484"
	req.Header.Set("X-Auth-Token", "wrong")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong token code = %d", rec.Code)
	}

	// Static files stay public (the login page must load without a token).
	if rec := doRawNoAuth(t, s, "GET", "/"); rec.Code != 200 {
		t.Errorf("static code = %d", rec.Code)
	}
}

func TestSecurityHeadersAndHostOriginChecks(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)

	rec := doRawNoAuth(t, s, "GET", "/api/session")
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP = %q", csp)
	}

	// Spoofed Host (DNS rebinding) is rejected.
	req := httptest.NewRequest("GET", "/api/session", nil)
	req.Host = "evil.example.com"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("bad host code = %d", rec.Code)
	}

	// Cross-origin browser requests are rejected.
	req = httptest.NewRequest("GET", "/api/session", nil)
	req.Host = "127.0.0.1:8484"
	req.Header.Set("Origin", "http://evil.example.com")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("bad origin code = %d", rec.Code)
	}

	// Same-origin requests are allowed.
	req = httptest.NewRequest("GET", "/api/session", nil)
	req.Host = "127.0.0.1:8484"
	req.Header.Set("Origin", "http://127.0.0.1:8484")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("same origin code = %d", rec.Code)
	}

	// localhost host names are accepted too.
	req = httptest.NewRequest("GET", "/api/session", nil)
	req.Host = "localhost:8484"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("localhost code = %d", rec.Code)
	}
}

func TestAllowRemoteDisablesHostGuard(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	s.SetAllowRemote(true)
	req := httptest.NewRequest("GET", "/api/session", nil)
	req.Host = "mail.example.com"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("remote code = %d", rec.Code)
	}
}
