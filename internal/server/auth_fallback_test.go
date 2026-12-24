package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
)

// callback drives a PKCE redirect back into the server (as the browser would).
func callback(t *testing.T, s *Server, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", "/?"+query, nil)
	req.Host = "127.0.0.1:8484"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAuthPKCEConsentFallback(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	authority.queue(successToken())
	s := newTestServer(t)
	h := testHandler(s)

	// Start with the default (Graph CLI) app.
	_, body := doJSON(t, h, "POST", "/api/auth/pkce/start", map[string]any{
		"email": "locked@corp.com", "tenant": "corp.com", "cloud": authority.srv.URL,
	})
	sessionID, _ := body["id"].(string)
	u, err := url.Parse(body["authUrl"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("client_id"); got != auth.DefaultClientID {
		t.Fatalf("initial client = %q", got)
	}
	state := u.Query().Get("state")

	// The tenant answers with "Approval required" (AADSTS65001).
	rec := callback(t, s, "error=access_denied&error_description="+
		url.QueryEscape("AADSTS65001: The user or administrator has not consented to use the application")+
		"&state="+url.QueryEscape(state))
	if rec.Code != http.StatusFound {
		t.Fatalf("callback code = %d", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got := loc.Query().Get("client_id"); got != auth.ClientOutlook {
		t.Fatalf("fallback client = %q (location %s)", got, loc)
	}
	newState := loc.Query().Get("state")
	if newState == state || newState == "" {
		t.Fatal("state must be regenerated for the new identity")
	}

	// The UI can tell the user what happened.
	_, status := doJSON(t, h, "GET", "/api/auth/device/status?id="+sessionID, nil)
	if status["switched"] != true || status["status"] != "pending" {
		t.Fatalf("status = %v", status)
	}

	// Another approval wall must not loop: the fallback is tried once.
	rec = callback(t, s, "error=access_denied&error_description="+
		url.QueryEscape("AADSTS65001: not consented")+"&state="+url.QueryEscape(newState))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?login=error" {
		t.Fatalf("second failure: code=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	_, status = doJSON(t, h, "GET", "/api/auth/device/status?id="+sessionID, nil)
	if status["status"] != "error" {
		t.Fatalf("status = %v", status)
	}
}

func TestAuthPKCEConsentFallbackSucceedsAndRemembers(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	authority.queue(successToken())
	s := newTestServer(t)
	h := testHandler(s)

	_, body := doJSON(t, h, "POST", "/api/auth/pkce/start", map[string]any{
		"email": "locked2@corp.com", "tenant": "corp.com", "cloud": authority.srv.URL,
	})
	sessionID, _ := body["id"].(string)
	u, _ := url.Parse(body["authUrl"].(string))

	// Approval wall → switch.
	rec := callback(t, s, "error=access_denied&error_description="+
		url.QueryEscape("AADSTS65001: admin consent required")+"&state="+url.QueryEscape(u.Query().Get("state")))
	if rec.Code != http.StatusFound {
		t.Fatalf("code = %d", rec.Code)
	}
	fallbackURL, _ := url.Parse(rec.Header().Get("Location"))
	if fallbackURL.Query().Get("client_id") != auth.ClientOutlook {
		t.Fatalf("fallback = %s", fallbackURL)
	}

	// The user completes sign-in on the fallback identity.
	rec = callback(t, s, "code=AUTHCODE&state="+url.QueryEscape(fallbackURL.Query().Get("state")))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/?login=complete&account=") {
		t.Fatalf("completion: code=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	_, status := doJSON(t, h, "GET", "/api/auth/device/status?id="+sessionID, nil)
	if status["status"] != "complete" {
		t.Fatalf("status = %v", status)
	}

	// The working identity is persisted so later sign-ins skip the wall.
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	acct, err := cfg.Find("locked2@corp.com")
	if err != nil {
		t.Fatal(err)
	}
	if acct.ClientID != "outlook" {
		t.Fatalf("remembered client = %q, want outlook", acct.ClientID)
	}
}

func TestAuthStartUsesConfiguredDefaultClient(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	s := newTestServer(t)
	h := testHandler(s)

	// Configure the global default sign-in app.
	code, _ := doJSON(t, h, "PUT", "/api/settings", map[string]any{
		"auth": map[string]any{"clientId": "outlook"},
	})
	if code != 200 {
		t.Fatalf("settings code = %d", code)
	}

	// The Outlook identity registers no loopback redirect, so a browser start
	// must answer with a device code instead of an authorize URL.
	_, body := doJSON(t, h, "POST", "/api/auth/pkce/start", map[string]any{
		"email": "defaults@corp.com", "cloud": authority.srv.URL,
	})
	if body["flow"] != "device" || body["userCode"] == nil {
		t.Fatalf("outlook start = %v", body)
	}
	if body["authUrl"] != nil {
		t.Fatalf("device start must not expose an authorize URL: %v", body)
	}

	// The Graph CLI identity does have a loopback redirect: keep the browser flow.
	_, body = doJSON(t, h, "POST", "/api/auth/pkce/start", map[string]any{
		"email": "explicit@corp.com", "cloud": authority.srv.URL, "clientId": "graph",
	})
	u, err := url.Parse(body["authUrl"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("client_id"); got != auth.DefaultClientID {
		t.Fatalf("graph client = %q", got)
	}
}

func TestAuthPKCERedirectRejectedSwitchesToDeviceCode(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	s := newTestServer(t)
	h := testHandler(s)

	// A custom client ID (loopback assumed) starts in the browser flow.
	_, body := doJSON(t, h, "POST", "/api/auth/pkce/start", map[string]any{
		"email": "custom@corp.com", "cloud": authority.srv.URL, "clientId": "11111111-2222-3333-4444-555555555555",
	})
	sessionID, _ := body["id"].(string)
	u, _ := url.Parse(body["authUrl"].(string))
	state := u.Query().Get("state")

	// Microsoft rejects the redirect URI (AADSTS50011).
	rec := callback(t, s, "error=invalid_request&error_description="+
		url.QueryEscape("AADSTS50011: The redirect URI 'http://localhost:8484/' specified in the request does not match the redirect URIs configured for the application")+
		"&state="+url.QueryEscape(state))
	if rec.Code != http.StatusFound {
		t.Fatalf("code = %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "devicelogin") && !strings.Contains(loc, "microsoft.com/device") {
		t.Fatalf("expected the device verification page, got %q", loc)
	}

	// The session continues as a device code flow on the same id.
	_, snap := doJSON(t, h, "GET", "/api/auth/device/status?id="+sessionID, nil)
	if snap["flow"] != "device" || snap["userCode"] == nil || snap["status"] != "pending" {
		t.Fatalf("snapshot = %v", snap)
	}
}

func TestAuthAppFlowStartAndCapture(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	authority.queue(successToken())
	s := newTestServer(t)
	h := testHandler(s)

	// Start the Android-style flow: the redirect is the app's own msauth URI.
	_, body := doJSON(t, h, "POST", "/api/auth/app/start", map[string]any{
		"email": "android@corp.com", "tenant": "corp.com", "clientId": "outlook", "cloud": authority.srv.URL,
	})
	u, err := url.Parse(body["authUrl"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("redirect_uri"); got != auth.AndroidAppRedirect {
		t.Fatalf("redirect_uri = %q", got)
	}
	if got := u.Query().Get("client_id"); got != auth.ClientOutlook {
		t.Fatalf("client = %q", got)
	}
	state := u.Query().Get("state")

	// The shell hands the intercepted redirect back to the server.
	redirect := auth.AndroidAppRedirect + "?code=APPCODE&state=" + url.QueryEscape(state)
	_, res := doJSON(t, h, "POST", "/api/auth/capture", map[string]any{"url": redirect})
	if res["status"] != "complete" {
		t.Fatalf("capture = %v", res)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	acct, err := cfg.Find("android@corp.com")
	if err != nil {
		t.Fatal(err)
	}
	if acct.ClientID != "outlook" {
		t.Fatalf("account = %+v", acct)
	}
	if got := auth.ResourceFor(*acct); got != auth.ResourceOutlook {
		t.Fatalf("resource = %q, want outlook", got)
	}
}

func TestAuthCaptureRedirectRejectedFallsBackToDeviceCode(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	s := newTestServer(t)
	h := testHandler(s)

	_, body := doJSON(t, h, "POST", "/api/auth/app/start", map[string]any{
		"email": "android2@corp.com", "clientId": "outlook", "cloud": authority.srv.URL,
	})
	u, _ := url.Parse(body["authUrl"].(string))

	// Entra says the redirect is not registered for this identity.
	redirect := auth.AndroidAppRedirect + "?error=invalid_request&error_description=" +
		url.QueryEscape("AADSTS50011: The redirect URI specified in the request does not match") +
		"&state=" + url.QueryEscape(u.Query().Get("state"))
	_, res := doJSON(t, h, "POST", "/api/auth/capture", map[string]any{"url": redirect})
	if res["flow"] != "device" || res["userCode"] == nil {
		t.Fatalf("expected the device code fallback, got %v", res)
	}
	if res["status"] != "pending" {
		t.Fatalf("status = %v", res)
	}
}

func TestAuthCaptureRejectsForeignURLs(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	h := testHandler(s)
	code, _ := doJSON(t, h, "POST", "/api/auth/capture", map[string]any{"url": "https://evil.example/?code=x&state=y"})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d", code)
	}
}
