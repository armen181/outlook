package auth

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"outlookgo/internal/config"
)

func TestPostFormBadJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<html>not json</html>")
	}))
	defer srv.Close()

	var out tokenResponse
	err := postForm(context.Background(), srv.URL, nil, &out)
	if err == nil || !strings.Contains(err.Error(), "oauth response") {
		t.Fatalf("err = %v", err)
	}
}

func TestTokenSourceRefreshTokenAccessor(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	acct := config.Account{Email: "ts@example.com"}
	if err := SaveToken(acct.Key(), &Token{AccessToken: "a", RefreshToken: "R-1", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	ts := NewTokenSource(acct, nil)
	rt, err := ts.RefreshToken()
	if err != nil || rt != "R-1" {
		t.Fatalf("refresh token = %q err=%v", rt, err)
	}

	other := config.Account{Email: "none@example.com"}
	ts2 := NewTokenSource(other, nil)
	if _, err := ts2.RefreshToken(); err == nil {
		t.Fatal("expected error without a stored token")
	}
}

func TestTransportReturnsCleanAuthError(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	acct := config.Account{Email: "missing@example.com"}
	client := NewHTTPClient(acct, nil)

	_, err := client.Get("http://127.0.0.1:1/")
	if err == nil {
		t.Fatal("expected error")
	}
	var authErr *Error
	if !errors.As(err, &authErr) {
		t.Fatalf("error type = %T (%v)", err, err)
	}
	if !strings.Contains(authErr.Error(), "not signed in") {
		t.Errorf("message = %q", authErr.Error())
	}
}

func TestTransportRetryPreservesBody(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(successToken())
	acct := testAccount(m.srv.URL)
	if err := SaveToken(acct.Key(), &Token{AccessToken: "T1", RefreshToken: "R", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	var bodies []string
	attempt := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt++
		data, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(data))
		if attempt == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer api.Close()

	client := NewHTTPClient(acct, nil)
	resp, err := client.Post(api.URL, "application/json", strings.NewReader(`{"keep":"me"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(bodies) != 2 || bodies[0] != `{"keep":"me"}` || bodies[1] != `{"keep":"me"}` {
		t.Fatalf("bodies = %v", bodies)
	}
}

func TestOpenBrowserHeadless(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-specific behavior")
	}
	t.Setenv("OUTLOOKGO_NO_BROWSER", "")
	t.Setenv("PATH", "")
	if err := OpenBrowser("http://example.com"); err == nil {
		t.Error("expected an error when xdg-open is unavailable")
	}
}

func TestOpenBrowserDisabled(t *testing.T) {
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	if err := OpenBrowser("http://example.com"); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestPKCEProviderErrorResponse(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	m := newMockAuthority(t, "common")
	acct := testAccount(m.srv.URL)

	var out safeBuffer
	done := make(chan error, 1)
	go func() {
		_, err := PKCELogin(context.Background(), acct, GraphScopes(), "", &out)
		done <- err
	}()

	q := waitForAuthorizeURL(t, &out)
	callback := q.Get("redirect_uri") + "?error=access_denied&error_description=user%20said%20no&state=" + q.Get("state")
	resp, err := http.Get(callback)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "sign-in failed") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout")
	}
}

func TestPKCETokenExchangeError(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	m := newMockAuthority(t, "common")
	m.queueToken(map[string]any{"error": "invalid_grant", "error_description": "code expired"})
	acct := testAccount(m.srv.URL)

	var out safeBuffer
	done := make(chan error, 1)
	go func() {
		_, err := PKCELogin(context.Background(), acct, GraphScopes(), "", &out)
		done <- err
	}()

	q := waitForAuthorizeURL(t, &out)
	resp, err := http.Get(q.Get("redirect_uri") + "?code=BAD&state=" + q.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "invalid_grant") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout")
	}
}

func TestPKCEFixedRedirectPort(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	m := newMockAuthority(t, "common")
	m.queueToken(successToken())
	acct := testAccount(m.srv.URL)

	// Reserve a port, then release it so PKCELogin can bind it.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	redirectURI := "http://localhost:" + strconv.Itoa(port) + "/callback"

	var out safeBuffer
	done := make(chan error, 1)
	go func() {
		_, err := PKCELogin(context.Background(), acct, GraphScopes(), redirectURI, &out)
		done <- err
	}()

	q := waitForAuthorizeURL(t, &out)
	if q.Get("redirect_uri") != redirectURI {
		t.Fatalf("redirect = %q", q.Get("redirect_uri"))
	}
	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/callback?code=C&state=" + q.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout")
	}
}

func TestDeviceCodeSlowDown(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(map[string]any{"error": "slow_down"})

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_, err := DeviceCodeLogin(ctx, testAccount(m.srv.URL), GraphScopes(), io.Discard)
	if err == nil {
		t.Fatal("expected timeout error after slow_down")
	}
}

func TestEnsureValidCorruptToken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)
	if err := os.MkdirAll(dir+"/tokens", 0o700); err != nil {
		t.Fatal(err)
	}
	acct := config.Account{Email: "corrupt@example.com"}
	if err := os.WriteFile(dir+"/tokens/"+acct.Key()+".json", []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureValid(context.Background(), acct, nil); err == nil {
		t.Fatal("expected error for corrupt token")
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short", 10); got != "short" {
		t.Errorf("truncate = %q", got)
	}
	if got := truncate("abcdefghij", 5); !strings.HasSuffix(got, "...") || len(got) != 8 {
		t.Errorf("truncate = %q", got)
	}
}

func TestEnsureValidRefreshError(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(map[string]any{"error": "invalid_grant", "error_description": "refresh token expired"})
	acct := testAccount(m.srv.URL)

	if err := SaveToken(acct.Key(), &Token{AccessToken: "old", RefreshToken: "bad", ExpiresAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	_, err := EnsureValid(context.Background(), acct, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatalf("err = %v", err)
	}
}
