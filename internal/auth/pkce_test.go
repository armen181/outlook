package auth

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// parseAuthorizeURL extracts query parameters from the authorize URL printed by PKCELogin.
func parseAuthorizeURL(t *testing.T, out string) url.Values {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "/authorize?") {
			u, err := url.Parse(line)
			if err != nil {
				t.Fatalf("parse authorize URL: %v", err)
			}
			return u.Query()
		}
	}
	t.Fatalf("no authorize URL in output: %q", out)
	return nil
}

func TestPKCELoginFullFlow(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	m := newMockAuthority(t, "common")
	m.queueToken(successToken())

	var out safeBuffer
	done := make(chan struct{})
	var (
		tok *Token
		err error
	)
	acct := testAccount(m.srv.URL)
	go func() {
		tok, err = PKCELogin(context.Background(), acct, GraphScopes(), "", &out)
		close(done)
	}()

	// Wait for the authorize URL, then act as the browser hitting the loopback redirect.
	q := waitForAuthorizeURL(t, &out)
	redirect := q.Get("redirect_uri")
	if redirect == "" {
		t.Fatal("no redirect_uri")
	}
	// Entra ID matches registered loopback redirects for public clients only for
	// the localhost host with the root path (any port).
	if !regexp.MustCompile(`^http://localhost:\d+/$`).MatchString(redirect) {
		t.Errorf("default redirect URI %q must be http://localhost:<port>/", redirect)
	}
	callback := redirect + "?code=TESTCODE&state=" + url.QueryEscape(q.Get("state"))
	resp, err := http.Get(callback)
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	resp.Body.Close()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for PKCELogin")
	}
	if err != nil {
		t.Fatalf("PKCELogin: %v", err)
	}
	if tok.AccessToken != "ACCESS-TOKEN" {
		t.Fatalf("token = %+v", tok)
	}

	req := m.lastRequest()
	if req.Get("grant_type") != "authorization_code" || req.Get("code") != "TESTCODE" {
		t.Errorf("token request = %v", req)
	}
	if req.Get("code_verifier") == "" || req.Get("redirect_uri") != redirect {
		t.Errorf("token request missing verifier/redirect: %v", req)
	}
	if q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		t.Errorf("authorize params missing PKCE: %v", q)
	}
}

func TestPKCELoginStateMismatch(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	m := newMockAuthority(t, "common")
	m.queueToken(successToken())
	acct := testAccount(m.srv.URL)

	var out safeBuffer
	done := make(chan error, 1)
	go func() {
		_, err := PKCELogin(context.Background(), acct, GraphScopes(), "", &out)
		done <- err
	}()

	q := waitForAuthorizeURL(t, &out)
	resp, err := http.Get(q.Get("redirect_uri") + "?code=X&state=wrong")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "state mismatch") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout")
	}
}
