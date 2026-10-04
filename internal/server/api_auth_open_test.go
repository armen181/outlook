package server

import (
	"net/http"
	"testing"
	"time"
)

func TestAuthOpenEndpoint(t *testing.T) {
	testConfigDir(t)
	authority := newMockAuthority(t)
	s := newTestServer(t)
	h := testHandler(s)

	// Stub the browser launcher so tests never spawn a real browser.
	opened := make(chan string, 4)
	restore := openBrowser
	openBrowser = func(u string) error {
		opened <- u
		return nil
	}
	t.Cleanup(func() { openBrowser = restore })

	waitOpened := func() string {
		t.Helper()
		select {
		case u := <-opened:
			return u
		case <-time.After(3 * time.Second):
			t.Fatal("browser was not launched")
			return ""
		}
	}

	// PKCE session: opens the authorize URL.
	code, body := doJSON(t, h, "POST", "/api/auth/pkce/start", map[string]any{
		"email": "open@contoso.com", "cloud": authority.srv.URL,
	})
	if code != 200 {
		t.Fatalf("pkce start code=%d body=%v", code, body)
	}
	authURL, _ := body["authUrl"].(string)
	code, openBody := doJSON(t, h, "POST", "/api/auth/open", map[string]any{"id": body["id"]})
	if code != 200 || openBody["url"] != authURL {
		t.Fatalf("open code=%d body=%v", code, openBody)
	}
	if got := waitOpened(); got != authURL {
		t.Fatalf("opened %q, want %q", got, authURL)
	}

	// Device session: opens the verification page.
	code, body = doJSON(t, h, "POST", "/api/auth/device/start", map[string]any{
		"email": "open2@contoso.com", "cloud": authority.srv.URL,
	})
	if code != 200 {
		t.Fatalf("device start code=%d body=%v", code, body)
	}
	code, openBody = doJSON(t, h, "POST", "/api/auth/open", map[string]any{"id": body["id"]})
	if code != 200 || openBody["url"] != "https://example.com/devicelogin" {
		t.Fatalf("device open code=%d body=%v", code, openBody)
	}
	if got := waitOpened(); got != "https://example.com/devicelogin" {
		t.Fatalf("opened %q", got)
	}

	// Unknown session and wrong method.
	if code, _ := doJSON(t, h, "POST", "/api/auth/open", map[string]any{"id": "nope"}); code != http.StatusNotFound {
		t.Errorf("unknown id code = %d", code)
	}
	if code, _ := doJSON(t, h, "GET", "/api/auth/open", nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET code = %d", code)
	}
	// The endpoint requires the session token like every other API call.
	if rec := doRawNoAuth(t, s, "POST", "/api/auth/open"); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated code = %d", rec.Code)
	}
}
