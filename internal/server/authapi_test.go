package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"outlookgo/internal/auth"
	"outlookgo/internal/testutil"
	"strings"
	"testing"
	"time"
)

func TestAuthDeviceFlowThroughAPI(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	authority.queue(successToken())
	s := newTestServer(t)

	code, body := doJSON(t, testHandler(s), "POST", "/api/auth/device/start", map[string]any{
		"email": "web@contoso.com", "tenant": "organizations", "cloud": authority.srv.URL,
	})
	if code != 200 {
		t.Fatalf("start code=%d body=%v", code, body)
	}
	if body["userCode"] != "CODE-42" {
		t.Fatalf("body = %v", body)
	}
	id, _ := body["id"].(string)

	// The background poller drives the session to completion.
	var status string
	testutil.WaitFor(t, 10*time.Second, "the device flow to complete", func() bool {
		_, b := doJSON(t, testHandler(s), "GET", "/api/auth/device/status?id="+id, nil)
		status, _ = b["status"].(string)
		return status == "complete" || status == "error"
	})
	if status != "complete" {
		t.Fatalf("status = %q", status)
	}

	// Account exists, signed in, and the token was stored.
	_, body = doJSON(t, testHandler(s), "GET", "/api/accounts", nil)
	accounts := body["accounts"].([]any)
	if len(accounts) != 1 {
		t.Fatalf("accounts = %v", accounts)
	}
	acct := accounts[0].(map[string]any)
	if acct["email"] != "web@contoso.com" || acct["signedIn"] != true {
		t.Errorf("account = %v", acct)
	}
	tok, err := auth.LoadToken(tokenKey("web@contoso.com"))
	if err != nil || tok.AccessToken != "WEB-ACCESS" {
		t.Fatalf("token = %+v err=%v", tok, err)
	}

	// Unknown session id → 404; GET on start → 405.
	if code, _ := doJSON(t, testHandler(s), "GET", "/api/auth/device/status?id=nope", nil); code != http.StatusNotFound {
		t.Errorf("unknown session code = %d", code)
	}
	if code, _ := doJSON(t, testHandler(s), "GET", "/api/auth/device/start", nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET start code = %d", code)
	}
}

func TestAuthPKCEFlowThroughAPI(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	authority.queue(successToken())
	s := newTestServer(t)

	code, body := doJSON(t, testHandler(s), "POST", "/api/auth/pkce/start", map[string]any{
		"email": "pkce@contoso.com", "tenant": "common", "cloud": authority.srv.URL,
	})
	if code != 200 {
		t.Fatalf("start code=%d body=%v", code, body)
	}
	authURL, _ := body["authUrl"].(string)
	id, _ := body["id"].(string)
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("redirect_uri") != "http://localhost:8484/" {
		t.Fatalf("redirect = %q", q.Get("redirect_uri"))
	}
	if q.Get("code_challenge_method") != "S256" {
		t.Errorf("challenge method = %q", q.Get("code_challenge_method"))
	}

	// The browser comes back to "/" with code and state.
	req := httptest.NewRequest("GET", "/?code=AUTHCODE&state="+url.QueryEscape(q.Get("state")), nil)
	req.Host = "127.0.0.1:8484"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/?login=complete&account=") {
		t.Fatalf("callback code=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	_, statusBody := doJSON(t, testHandler(s), "GET", "/api/auth/device/status?id="+id, nil)
	if statusBody["status"] != "complete" {
		t.Fatalf("status = %v", statusBody)
	}
	tok, err := auth.LoadToken(tokenKey("pkce@contoso.com"))
	if err != nil || tok.AccessToken != "WEB-ACCESS" {
		t.Fatalf("token = %+v err=%v", tok, err)
	}

	// A second callback with the same state is still handled (idempotent exchange
	// failure surfaces as an error state, not a crash).
	req = httptest.NewRequest("GET", "/?code=OTHER&state="+url.QueryEscape(q.Get("state")), nil)
	req.Host = "127.0.0.1:8484"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("second callback code=%d", rec.Code)
	}
}

func TestAuthPKCEProviderError(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	s := newTestServer(t)

	_, body := doJSON(t, testHandler(s), "POST", "/api/auth/pkce/start", map[string]any{
		"email": "pkce2@contoso.com", "cloud": authority.srv.URL,
	})
	u, err := url.Parse(body["authUrl"].(string))
	if err != nil {
		t.Fatal(err)
	}
	state := u.Query().Get("state")

	req := httptest.NewRequest("GET", "/?error=access_denied&error_description=user+said+no&state="+url.QueryEscape(state), nil)
	req.Host = "127.0.0.1:8484"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?login=error" {
		t.Fatalf("code=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	_, status := doJSON(t, testHandler(s), "GET", "/api/auth/device/status?id="+body["id"].(string), nil)
	if status["status"] != "error" || !strings.Contains(status["error"].(string), "access_denied") {
		t.Fatalf("status = %v", status)
	}
}

func TestAuthIMAPLoginThroughAPI(t *testing.T) {
	testConfigDir(t)
	host, port := startIMAPServer(t)
	s := newTestServer(t)

	code, body := doJSON(t, testHandler(s), "POST", "/api/auth/imap", map[string]any{
		"email": "box@example.com", "imapHost": host, "imapPort": port,
		"smtpHost": host, "smtpPort": port, "password": "app-password",
		"username": "bob@gmail.com",
	})
	if code != 200 {
		t.Fatalf("imap login code=%d body=%v", code, body)
	}

	_, accounts := doJSON(t, testHandler(s), "GET", "/api/accounts", nil)
	list := accounts["accounts"].([]any)
	if len(list) != 1 {
		t.Fatalf("accounts = %v", list)
	}
	acct := list[0].(map[string]any)
	if acct["protocol"] != "imap" || acct["signedIn"] != true {
		t.Errorf("account = %v", acct)
	}

	// The new account is immediately usable.
	code, body = doJSON(t, testHandler(s), "GET", "/api/mail/messages?account=box@example.com", nil)
	if code != 200 || len(body["messages"].([]any)) != 1 {
		t.Fatalf("messages code=%d body=%v", code, body)
	}

	// Wrong password is rejected and nothing is stored.
	code, body = doJSON(t, testHandler(s), "POST", "/api/auth/imap", map[string]any{
		"email": "box2@example.com", "imapHost": host, "imapPort": port, "password": "wrong",
		"username": "bob@gmail.com",
	})
	if code != http.StatusBadGateway || !strings.Contains(body["error"].(string), "IMAP sign-in failed") {
		t.Fatalf("bad password code=%d body=%v", code, body)
	}
	_, accounts = doJSON(t, testHandler(s), "GET", "/api/accounts", nil)
	if len(accounts["accounts"].([]any)) != 1 {
		t.Errorf("failed login must not add an account: %v", accounts)
	}
}

func TestAuthValidationErrors(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	h := testHandler(s)

	cases := []struct {
		path string
		body map[string]any
		want string
	}{
		{"/api/auth/device/start", map[string]any{}, "valid email"},
		{"/api/auth/device/start", map[string]any{"email": "not-an-email"}, "valid email"},
		{"/api/auth/imap", map[string]any{"email": "a@b.com"}, "password is required"},
		{"/api/auth/imap", map[string]any{"email": "a@b.com", "password": "x"}, "IMAP host is required"},
		{"/api/auth/pkce/start", map[string]any{"email": "not-an-email"}, "valid email"},
	}
	for _, tc := range cases {
		code, body := doJSON(t, h, "POST", tc.path, tc.body)
		if code == 200 {
			t.Errorf("%s %v unexpectedly succeeded", tc.path, tc.body)
			continue
		}
		if tc.want != "" && !strings.Contains(body["error"].(string), tc.want) {
			t.Errorf("%s error = %q, want substring %q", tc.path, body["error"], tc.want)
		}
	}
}

func TestAuthLogoutAndDefault(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	s := newTestServer(t)

	// Two accounts via device flow.
	for i, email := range []string{"one@contoso.com", "two@contoso.com"} {
		authority.queue(successToken())
		_, body := doJSON(t, testHandler(s), "POST", "/api/auth/device/start", map[string]any{
			"email": email, "cloud": authority.srv.URL,
		})
		id, _ := body["id"].(string)
		var last map[string]any
		testutil.WaitFor(t, 10*time.Second, "the device flow to complete", func() bool {
			_, last = doJSON(t, testHandler(s), "GET", "/api/auth/device/status?id="+id, nil)
			return last["status"] == "complete" || last["status"] == "error"
		})
		if last["status"] != "complete" {
			t.Fatalf("account %d status = %v", i, last)
		}
	}

	// Make the second account default.
	if code, _ := doJSON(t, testHandler(s), "POST", "/api/auth/default", map[string]any{"email": "two@contoso.com"}); code != 200 {
		t.Fatalf("default code = %d", code)
	}
	_, accounts := doJSON(t, testHandler(s), "GET", "/api/accounts", nil)
	for _, a := range accounts["accounts"].([]any) {
		m := a.(map[string]any)
		if m["email"] == "two@contoso.com" && m["default"] != true {
			t.Errorf("default not applied: %v", m)
		}
	}

	// Logout removes the account and its token.
	if code, _ := doJSON(t, testHandler(s), "POST", "/api/auth/logout", map[string]any{"email": "one@contoso.com"}); code != 200 {
		t.Fatalf("logout code = %d", code)
	}
	if _, err := auth.LoadToken(tokenKey("one@contoso.com")); err == nil {
		t.Error("token still present after logout")
	}
	_, accounts = doJSON(t, testHandler(s), "GET", "/api/accounts", nil)
	if len(accounts["accounts"].([]any)) != 1 {
		t.Errorf("accounts after logout = %v", accounts)
	}

	// Unknown account errors.
	if code, _ := doJSON(t, testHandler(s), "POST", "/api/auth/logout", map[string]any{"email": "nobody@contoso.com"}); code != http.StatusBadRequest {
		t.Errorf("logout unknown code = %d", code)
	}
	if code, _ := doJSON(t, testHandler(s), "POST", "/api/auth/default", map[string]any{"email": "nobody@contoso.com"}); code != http.StatusBadRequest {
		t.Errorf("default unknown code = %d", code)
	}
}

func TestAuthProviders(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	code, body := doJSON(t, testHandler(s), "GET", "/api/auth/providers", nil)
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	providers := body["providers"].(map[string]any)
	if providers["gmail"] == nil {
		t.Errorf("providers = %v", providers)
	}
}
